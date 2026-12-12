import json, collections
from lib import *
FILLED = A + "/adjudicate/filled/"
out = {}
DETN = sc.DET
def detok(gold_row, sys_row, space):
    gc = sc.token_canon(gold_row, space, "g")[0]; scn = sc.token_canon(sys_row, space, "s")[0]
    gd, sd = sc.det_features(gc), sc.det_features(scn)
    r = {}
    for k in DETN:
        if k == "Gender" and gc["gender"] is None: continue
        r["det_" + k] = gd[k] == sd[k]
    r["det_all"] = all(r.values())
    return r
def getr(t, p, f):
    return M(f)(t[p]["r"])
FIELDS = {"agdt": ["lemma", "lemma_alias", "pos", "postag", "det_all", "uas", "las", "las_base", "las_co"],
          "ud": ["lemma", "lemma_alias", "pos", "postag", "det_all", "upos_na"]}
def val(t, p, f):
    r = t[p]["r"]
    if f == "postag": return r.get("postag_ok") is not None, r.get("postag_ok")
    if f == "det_all": return True, t[p]["det"]["det_all"]
    if f.startswith("det_"): return f in t[p]["det"], t[p]["det"].get(f)
    return M(f)(r)
for name in ("agdt_prose_heldout", "proiel_att_test"):
    S = Set(name); sp = S.space
    for p, fn in (("ens", A + "/ens/%s.ens.conllu" % name), ("A", A + "/ens/%s.A.conllu" % name)):
        sysS = sc.read(fn)
        pt = [json.loads(l) for l in open("%s/pt/%s_%s.jsonl" % (A, p, name))]
        for t in S.toks:
            t[p] = {"r": pt[t["i"]]}
    for p in ("lp", "A", "ens"):
        sysS = S.sys[p] if p == "lp" else sc.read(A + "/ens/%s.%s.conllu" % (name, p))
        for t in S.toks:
            t[p]["det"] = detok(S.G[t["s"]]["toks"][t["id"] - 1], sysS[t["s"]]["toks"][t["id"] - 1], sp)
    # latincy for token set masks
    sels = {"LP-held-out": lambda t: t["ho"]["lp"], "LP+LatinCy held-out": lambda t: t["ho"]["lp"] and t["ho"]["latincy"]}
    res = {}
    for sl, sel in sels.items():
        res[sl] = {}
        for cmp in ("lp", "A"):
            res[sl]["ens vs " + cmp] = {}
            for f in FIELDS[sp] + ["det_VerbForm", "det_Mood", "det_Case", "det_Tense", "det_Aspect", "det_Gender", "det_Number"]:
                if f == "upos_na": continue
                rows = []
                for t in S.toks:
                    if not sel(t): continue
                    a1, o1 = val(t, "ens", f); a2, o2 = val(t, cmp, f)
                    if a1 and a2 and o1 is not None and o2 is not None: rows.append((t["s"], o1, o2))
                res[sl]["ens vs " + cmp][f] = boot_diff(rows)
        # also A vs lp
        res[sl]["A vs lp"] = {}
        for f in ("lemma", "pos", "postag"):
            rows = []
            for t in S.toks:
                if not sel(t): continue
                a1, o1 = val(t, "A", f); a2, o2 = val(t, "lp", f)
                if a1 and a2 and o1 is not None and o2 is not None: rows.append((t["s"], o1, o2))
            res[sl]["A vs lp"][f] = boot_diff(rows)
    # breakdown over flagged tokens (LP-held-out)
    dec = {}
    for l in open(FILLED + name + ".jsonl"):
        r = json.loads(l)
        for x in r["flagged"]: dec[(r["s"], x["id"])] = x
    ch = json.load(open(A + "/ens/changes.json"))[name]
    bd = collections.defaultdict(lambda: collections.Counter())
    for t in S.toks:
        if not t["ho"]["lp"]: continue
        x = dec.get((t["s"], t["id"]))
        if not x: continue
        d = x["decision"] or {}
        for grp in ("source=" + str(d.get("source")), "conf=" + str(d.get("conf")), "all flagged"):
            b = bd[grp]; b["tokens"] += 1
            for f, fld in (("lemma", "lemma"), ("pos", "pos"), ("postag", "postag"), ("head", "uas"), ("las", "las")):
                a1, o1 = val(t, "lp", fld); a2, o2 = val(t, "ens", fld)
                if not (a1 and a2) or o1 is None or o2 is None: continue
                b[f + "_n"] += 1; b[f + "_lp_ok"] += o1; b[f + "_ens_ok"] += o2
                b[f + "_fixed"] += (not o1) and o2; b[f + "_broken"] += o1 and (not o2)
    # changed-field decision accuracy (final value correct)
    chg = collections.defaultdict(lambda: collections.Counter())
    for t in S.toks:
        if not t["ho"]["lp"]: continue
        x = dec.get((t["s"], t["id"]))
        if not x or not x["decision"]: continue
        d = x["decision"]
        for fld, key in (("lemma", "lemma"), ("postag", "postag"), ("head", "uas"), ("rel", "las_base")):
            if d.get(fld) is None or (fld in ("lemma",) and d[fld] == t["lp"]["lemma"]) : continue
            if fld == "postag" and d[fld] == t["lp"]["xpos"]: continue
            if fld == "head" and str(d[fld]) == t["lp"]["head"]: continue
            if fld == "rel" and d[fld] == t["lp"]["rel"]: continue
            if fld == "rel": key = "las"
            a1, o1 = val(t, "lp", key); a2, o2 = val(t, "ens", key)
            if o1 is None or o2 is None: continue
            for grp in ("source=" + d.get("source", ""), "conf=" + d.get("conf", ""), "all"):
                c = chg[(fld, grp)]; c["n"] += 1; c["final_ok"] += o2; c["lp_ok"] += o1; c["fixed"] += (not o1) and o2; c["broken"] += o1 and (not o2)
    # head-change detail
    hd = collections.Counter()
    for t in S.toks:
        x = dec.get((t["s"], t["id"]))
        if not t["ho"]["lp"] or not x or not x["decision"]: continue
        d = x["decision"]
        if d.get("head") is not None and str(d["head"]) != t["lp"]["head"]:
            hd["n"] += 1; hd["lp_head_ok"] += t["lp"]["r"]["head_ok"]; hd["ens_head_ok"] += t["ens"]["r"]["head_ok"]
            hd["lp_las_ok"] += t["lp"]["r"]["las_ok"]; hd["ens_las_ok"] += t["ens"]["r"]["las_ok"]
    # unflagged-token LP error left, flagged LP errors total
    tot = collections.Counter()
    for t in S.toks:
        if not t["ho"]["lp"]: continue
        fl = (t["s"], t["id"]) in dec
        for f in ("lemma", "pos", "uas", "las"):
            a, o = val(t, "lp", f)
            if a and o is not None and not o: tot[f + ("_flagged" if fl else "_unflagged") + "_lp_errors"] += 1
    out[name] = {"res": res, "breakdown": {k: dict(v) for k, v in bd.items()}, "changed": {"%s|%s" % k: dict(v) for k, v in chg.items()}, "head_changes": dict(hd), "lp_errors": dict(tot)}
json.dump(out, open("ensscore.json", "w"), indent=1)
print("ok")

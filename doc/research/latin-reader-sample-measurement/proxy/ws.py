"""Items 5 and 6: reader-sample flagged share + clusters, and gold-free adjudication worksheets.
Builds uniform token views {form,id,punct,pipe: {lemma,lkey,pos,xpos,head,rel}} for the reader and for proxy sets (no gold read here)."""
import json, re, os, collections, subprocess
from lib import *
from fixauxk import fix

W = os.path.expanduser("~/.cache/scratch/wf3857")
os.makedirs(A + "/adjudicate", exist_ok=True)
AG = re.compile(sc.AGDT_TAG)
TOOLS = ["lp", "latincy", "stanza", "colla"]
TN = {"lp": "latinpipe", "latincy": "latincy_trf", "stanza": "stanza_perseus", "colla": "collatinus"}
COLLA_POS = {"n": "n", "a": "a", "p": "p", "v": "v", "w": "v", "d": "d", "c": "c", "r": "r", "i": "i", "m": "m", "e": "e", "x": "x"}


def view_row(t):
    xp = t[4] if AG.match(t[4] or "") else None
    return {"lemma": t[2], "lkey": lkey(t[2]), "pos": xp[0] if xp else None, "xpos": xp, "head": t[6], "rel": t[7], "upos": t[3]}


def punct_tok(t):
    return t[3] == "PUNCT" or t[4].startswith("u")


# ------------------------------------------------------------ reader
def reader_views():
    sample = sc.read(W + "/src/sample.conllu")
    lp = sc.read(W + "/route-a/out/latinpipe.conllu")
    fix(W + "/route-a/out/latincy_trf_agdt.conllu", A + "/reader/latincy_fx.conllu")
    fix(A + "/reader/stanza_perseus_agdt_nativexpos.conllu", A + "/reader/stanza_fx.conllu")
    lc = sc.read(A + "/reader/latincy_fx.conllu")
    st = sc.read(A + "/reader/stanza_fx.conllu")
    cand = [json.loads(l) for l in open(W + "/route-b/candidates.jsonl")]
    ci = 0
    sents = []
    for si, s in enumerate(sample):
        toks = []
        for ti, t in enumerate(s["toks"]):
            c = cand[ci]; ci += 1
            assert c["sent_id"] == s["meta"]["sent_id"] and c["id"] == int(t[0]), (c["sent_id"], t[0])
            v = {"id": int(t[0]), "form": t[1], "punct": bool(c.get("punct"))}
            for nm, src in (("lp", lp), ("latincy", lc), ("stanza", st)):
                r = src[si]["toks"][ti]
                v[nm] = view_row(r)
                if v[nm]["pos"] is None:  # LatinCy/LP punct or odd xpos
                    v[nm]["pos"] = "u" if punct_tok(r) else None
            tg = None if v["punct"] else c["tool"]["collatinus_tagger"]
            if v["punct"]:
                v["colla"] = {"lemma": t[1], "lkey": lkey(t[1]), "pos": "u", "xpos": None, "head": None, "rel": None, "alts": []}
            elif tg is None:  # enclitic folded into its host by the tagger: rule-filled like the proxy
                v["colla"] = {"lemma": "que", "lkey": "que", "pos": "c", "xpos": "c--------", "head": None, "rel": None, "alts": [], "note": "enclitic, rule-filled"}
            else:
                alts = tg["lemma_norm"]
                v["colla"] = {"lemma": tg["lemma"].split(",")[0].strip(), "lkey": ALIAS.get(alts[0], alts[0]), "pos": COLLA_POS.get(tg["tag"][:1]), "xpos": None,
                              "head": None, "rel": None, "alts": alts, "tag": tg["tag"], "morph": tg["morph"]}
            toks.append(v)
        sents.append({"set": "reader_sample", "s": si, "sent_id": s["meta"]["sent_id"], "toks": toks})
    return sents


# ------------------------------------------------------------ proxy sets (outputs only; gold untouched except sentence selection by split meta)
def ud2agdt_postag(path_in, path_out):
    subprocess.run(["python3", "-I", W + "/ud2agdt/ud2agdt.py", path_in, path_out], check=True)


def proxy_views(name, sel_sent):
    S = Set(name)
    # postags for UD sets: LatinCy (converted), others native AGDT xpos
    extra = {}
    if S.space == "ud":
        os.makedirs(A + "/conv", exist_ok=True)
        ud2agdt_postag(R + "/latincy_trf/%s.ud.conllu" % name, A + "/conv/latincy_%s.conllu" % name)
        extra["latincy"] = sc.read(A + "/conv/latincy_%s.conllu" % name)
    alts = sc.read(R + "/collatinus/%s.alts.conllu" % name)
    sents = {}
    for t in S.toks:
        if not sel_sent(t["meta"]):
            continue
        si, ti = t["s"], t["id"] - 1
        v = {"id": t["id"], "form": t["form"], "punct": not re.search(r"\w", t["form"])}
        for nm in TOOLS + (["latincy_fx", "stanza_fx"] if S.space == "agdt" else []):
            r = S.sys[nm][si]["toks"][ti]
            vr = view_row(r)
            if nm == "latincy" and S.space == "ud":
                vr = view_row(extra["latincy"][si]["toks"][ti])
                vr["lemma"] = r[2]; vr["lkey"] = lkey(r[2])
            if vr["pos"] is None:
                vr["pos"] = "u" if punct_tok(r) else None
            if nm == "colla":
                vr["alts"] = [a for a in re.split(r"[,/| ]+", alts[si]["toks"][ti][2]) if a]
                vr["head"] = vr["rel"] = None
            v[nm] = vr
        sents.setdefault(si, {"set": name, "s": si, "sent_id": S.G[si]["meta"].get("sent_id"), "toks": []})["toks"].append(v)
    return S.space, list(sents.values())


# ------------------------------------------------------------ flags
def flags(v, with_head):
    fl = []
    if v["punct"]:
        keys_l = keys_p = set()
    else:
        keys_l = {v[p]["lkey"] for p in TOOLS}
        keys_p = {v[p]["pos"] for p in TOOLS}
    if len(keys_l) > 1:
        fl.append("lemma")
    if len(keys_p) > 1:
        fl.append("pos")
    if with_head:
        lh, ch, sh = v["lp"]["head"], v["latincy_fx"]["head"] if "latincy_fx" in v else v["latincy"]["head"], v["stanza_fx"]["head"] if "stanza_fx" in v else v["stanza"]["head"]
        if ch == sh != lh:
            fl.append("head")
    return fl


def head_any(v):
    lh = v["lp"]["head"]
    c = v["latincy_fx"] if "latincy_fx" in v else v["latincy"]
    s = v["stanza_fx"] if "stanza_fx" in v else v["stanza"]
    return c["head"] != lh or s["head"] != lh


def clusters(v, first):
    out = []
    lp = v["lp"]
    x = lp["xpos"] or "---------"
    out.append("pos=" + (lp["pos"] or "?"))
    if x[4] == "p":
        out.append("participle")
    if x[4] in "dgu":
        out.append("gerund/gerundive/supine")
    if x[4] in "i s m".split() or (x[0] == "v" and x[4] in "ism"):
        out.append("finite verb")
    if x[4] == "n":
        out.append("infinitive")
    if v["form"][:1].isupper() and not first and not v["punct"]:
        out.append("capitalised non-initial (proper name proxy)")
    if first and not v["punct"]:
        out.append("sentence-initial")
    if x[0] == "p":
        out.append("pronoun/determiner")
    if v["lp"]["lemma"].lower() in ("sum", "esse"):
        out.append("lemma sum")
    return out


def summarise(sents, with_head, words_only=True):
    n = 0
    c = collections.Counter()
    cl = collections.defaultdict(lambda: collections.Counter())
    for s in sents:
        first = True
        for v in s["toks"]:
            if v["punct"]:
                continue
            fl = flags(v, with_head)
            n += 1
            c["any"] += bool(fl)
            for k in ("lemma", "pos", "head"):
                c[k] += k in fl
            c["head_any"] += head_any(v) if with_head else 0
            for g in clusters(v, first):
                cl[g]["n"] += 1
                cl[g]["flag"] += bool(fl)
                for k in ("lemma", "pos", "head"):
                    cl[g][k] += k in fl
            first = False
    return n, c, cl


if __name__ == "__main__":
    res = {}
    rs = reader_views()
    # the reader's heads: LatinCy/Stanza converted+AuxK-fixed, same as proxy
    n, c, cl = summarise(rs, True)
    res["reader_sample"] = {"word_tokens": n, "counts": dict(c), "clusters": {k: dict(v) for k, v in cl.items()}}
    cands = {}
    for name in SETS:
        if name == "agdt_prose_heldout":
            sp, sv = proxy_views(name, lambda m: m.get("mou_lp_split") == "test" and m.get("mou_ov_lp_train") == "0")
            cands[name] = sv
            n, c, cl = summarise(sv, True)
        else:
            sp, sv = proxy_views(name, lambda m: m.get("mou_ov_lp_train") == "0")
            cands[name] = sv
            n, c, cl = summarise(sv, False)
        res[name] = {"word_tokens": n, "counts": dict(c), "clusters": {k: dict(v) for k, v in cl.items()}}
    json.dump(res, open(A + "/flagged.json", "w"), indent=1)

    # ---------------------------------------------------------- worksheets (no gold)
    def cand_rec(v, nm, with_tree):
        r = v[nm]
        d = {"lemma": r["lemma"], "postag": r["xpos"]}
        if with_tree and r["head"] is not None:
            d["head"] = int(r["head"]); d["rel"] = r["rel"]
        if nm == "colla":
            d["lemma_alternatives"] = r.get("alts", [])
        return d

    def sheet(sents, with_head, path, treesets):
        nflag = ntok = 0
        with open(path, "w") as f:
            for s in sents:
                toks = s["toks"]
                forms = {v["id"]: v["form"] for v in toks}
                lpctx = []
                for v in toks:
                    h = int(v["lp"]["head"]) if v["lp"]["head"] not in (None, "_") else None
                    lpctx.append({"id": v["id"], "form": v["form"], "lemma": v["lp"]["lemma"], "postag": v["lp"]["xpos"], "head": h,
                                  "rel": v["lp"]["rel"], "head_form": forms.get(h) if h else None})
                fl_list = []
                for v in toks:
                    ntok += 1
                    fl = flags(v, with_head)
                    if not fl:
                        continue
                    nflag += 1
                    cd = {}
                    for p in TOOLS:
                        key = p + "_fx" if (p + "_fx") in v else p
                        d = cand_rec({**v, p: v[key]}, p, with_head and p != "colla")
                        if "head" in d:
                            d["head_form"] = forms.get(d["head"])
                        cd[TN[p]] = d
                    fl_list.append({"id": v["id"], "form": v["form"], "punct": v["punct"], "flags": fl, "candidates": cd, "decision": None})
                rec = {"set": s["set"], "s": s["s"], "sent_id": s["sent_id"], "forms": [v["form"] for v in toks],
                       "latinpipe_analysis": lpctx, "flagged": fl_list}
                f.write(json.dumps(rec, ensure_ascii=False) + "\n")
        return nflag, ntok

    stats = {}
    stats["agdt_prose_heldout"] = sheet(cands["agdt_prose_heldout"], True, A + "/adjudicate/agdt_prose_heldout.jsonl", True)
    stats["proiel_att_test"] = sheet(cands["proiel_att_test"], False, A + "/adjudicate/proiel_att_test.jsonl", False)
    stats["reader_sample"] = sheet(rs, True, A + "/adjudicate/reader_sample.jsonl", True)
    json.dump(stats, open(A + "/adjudicate/_stats.json", "w"))
    print(stats)
    for k, v in res.items():
        n = v["word_tokens"]
        print(k, n, {a: round(100 * b / n, 1) for a, b in v["counts"].items()})

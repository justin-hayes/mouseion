"""Items 3 and 4: no-LLM ensembles and disagreement flags on the proxy. Aggregates only -> ens.json, ens.md"""
import json, collections
from lib import *

ORDER = ["lp", "latincy", "stanza", "colla"]
HEADV = ["lp", "latincy_fx", "stanza_fx"]


def vote(cands, order):
    """cands: dict voter -> key. majority; ties resolved to LP's if LP is among the tied, else priority order. returns winner voter"""
    cnt = collections.Counter(cands.values())
    top = max(cnt.values())
    tied = [k for k, v in cnt.items() if v == top]
    if len(tied) == 1:
        key = tied[0]
    elif cands.get("lp") in tied:
        key = cands["lp"]
    else:
        key = next(cands[v] for v in order if v in cands and cands[v] in tied)
    return next(v for v in order if v in cands and cands[v] == key)


def build(S, sel, voters4):
    """per token: lemma/pos/las outcomes for each system"""
    rows = []
    for t in S.toks:
        if not sel(t):
            continue
        lk = {p: t[p]["lkey"] for p in voters4}
        ps = {p: t[p]["pos"] for p in voters4}
        lk3 = {p: lk[p] for p in voters4 if p != "colla"}
        ps3 = {p: ps[p] for p in voters4 if p != "colla"}
        r = {"s": t["s"], "punct": t["punct"], "i": t["i"]}
        ok = lambda p, f: t[p]["r"][f]
        # lemma sources
        w4 = vote(lk, ORDER); w3 = vote(lk3, ORDER)
        r["lem"] = {"LatinPipe": ok("lp", "lemma_norm_ok"), "LatinCy": ok("latincy", "lemma_norm_ok"),
                    "A: LP + LatinCy lemma": ok("latincy", "lemma_norm_ok"),
                    "B4: lemma majority LP/LatinCy/Stanza/Colla": ok(w4, "lemma_norm_ok"),
                    "B3: lemma majority LP/LatinCy/Stanza": ok(w3, "lemma_norm_ok"),
                    "oracle (any of 4 right)": any(ok(p, "lemma_norm_ok") for p in voters4)}
        # B-variant: LatinCy lemma unless LatinCy and Stanza/Colla... (LatinCy default, LP overrides only when 2 others agree with LP)
        r["lem"]["B2: LatinCy lemma, overridden when LP+Stanza agree"] = ok("lp", "lemma_norm_ok") if (lk["lp"] == lk["stanza"] != lk["latincy"]) else ok("latincy", "lemma_norm_ok")
        pw4 = vote(ps, ORDER); pw3 = vote(ps3, ORDER)
        r["pos"] = {"LatinPipe": ok("lp", "pos_letter_ok"), "LatinCy": ok("latincy", "pos_letter_ok"),
                    "C1: LatinCy lemma+UPOS (LP tree)": ok("latincy", "pos_letter_ok"),
                    "C2: POS majority of 4": ok(pw4, "pos_letter_ok"),
                    "C2b: POS majority LP/LatinCy/Stanza": ok(pw3, "pos_letter_ok"),
                    "oracle (any of 4 right)": any(ok(p, "pos_letter_ok") for p in voters4)}
        if S.space == "agdt":
            hv = {p: t[p]["head"] for p in HEADV}
            hw = vote(hv, HEADV)
            r["las"] = {"LatinPipe": ok("lp", "las_ok"), "LatinCy+AuxK": ok("latincy_fx", "las_ok"),
                        "C3: head majority LP/LatinCy/Stanza (LP tiebreak)": ok(hw, "las_ok"),
                        "oracle (any of 3 right)": any(ok(p, "las_ok") for p in HEADV)}
            r["uas"] = {"LatinPipe": ok("lp", "head_ok"), "C3: head majority LP/LatinCy/Stanza (LP tiebreak)": ok(hw, "head_ok"),
                        "oracle (any of 3 right)": any(ok(p, "head_ok") for p in HEADV)}
            r["f_head"] = any(t["lp"]["head"] != t[p]["head"] for p in ("latincy_fx", "stanza_fx"))
            r["f_head2"] = t["latincy_fx"]["head"] == t["stanza_fx"]["head"] != t["lp"]["head"]
            r["lp_las_ok"] = ok("lp", "las_ok")
        r["f_lem"] = len(set(lk.values())) > 1
        r["f_lem3"] = len(set(lk3.values())) > 1
        r["f_pos"] = len(set(ps.values())) > 1
        r["f_pos3"] = len(set(ps3.values())) > 1
        # coherence of lemma swaps relative to LP
        for nm, w in (("A", "latincy"), ("B4", w4), ("B3", w3)):
            sw = lk["lp"] != t[w]["lkey"]
            r["swap_" + nm] = sw
            r["incoh_" + nm] = sw and (t[w]["pos"] != t["lp"]["pos"])
        rows.append(r)
    return rows


def analyse(S, rows, npn):
    rr = [r for r in rows if not (npn and r["punct"])]
    out = {"n": len(rr), "sentences": len({r["s"] for r in rr}), "systems": {}, "coherence": {}, "flags": {}}
    for field in ("lem", "pos", "las", "uas"):
        if field not in rr[0]:
            continue
        out["systems"][field] = {}
        for nm in rr[0][field]:
            d = boot_diff([(r["s"], r[field][nm], r[field]["LatinPipe"]) for r in rr])
            out["systems"][field][nm] = d
    for nm in ("A", "B4", "B3"):
        n = len(rr)
        sw = sum(r["swap_" + nm] for r in rr)
        ic = sum(r["incoh_" + nm] for r in rr)
        gain = sum(1 for r in rr if r["swap_" + nm] and r["lem"]["A: LP + LatinCy lemma" if nm == "A" else ("B4: lemma majority LP/LatinCy/Stanza/Colla" if nm == "B4" else "B3: lemma majority LP/LatinCy/Stanza")] and not r["lem"]["LatinPipe"])
        loss = sum(1 for r in rr if r["swap_" + nm] and not r["lem"]["A: LP + LatinCy lemma" if nm == "A" else ("B4: lemma majority LP/LatinCy/Stanza/Colla" if nm == "B4" else "B3: lemma majority LP/LatinCy/Stanza")] and r["lem"]["LatinPipe"])
        out["coherence"][nm] = {"swapped": sw / n, "swapped_n": sw, "donor_pos_disagrees_with_final_pos_share_of_swaps": (ic / sw if sw else None),
                                "incoherent_share_of_tokens": ic / n, "swaps_fixing_LP_error": gain, "swaps_breaking_LP_correct": loss}
    # best implementable combination per field (point accuracy)
    best = {}
    for field in out["systems"]:
        c = {k: v["a"] for k, v in out["systems"][field].items() if not k.startswith("oracle") and k not in ("LatinPipe", "LatinCy", "LatinCy+AuxK")}
        best[field] = max(c, key=c.get)
    out["best"] = best
    # flags vs errors
    flagdefs = {"lemma disagreement (4 tools)": lambda r: r["f_lem"], "lemma disagreement (LP/LatinCy/Stanza)": lambda r: r["f_lem3"],
                "POS-letter disagreement (4)": lambda r: r["f_pos"], "POS-letter disagreement (LP/LatinCy/Stanza)": lambda r: r["f_pos3"]}
    if "las" in rr[0]:
        flagdefs["head disagreement (LP vs LatinCy/Stanza trees)"] = lambda r: r["f_head"]
        flagdefs["head: LatinCy and Stanza trees agree with each other, differ from LP"] = lambda r: r["f_head2"]
        flagdefs["union (lemma4 | POS4 | head any)"] = lambda r: r["f_lem"] or r["f_pos"] or r["f_head"]
        flagdefs["union-strict (lemma4 | POS4 | head agree-differ)"] = lambda r: r["f_lem"] or r["f_pos"] or r["f_head2"]
    else:
        flagdefs["union (lemma4 | POS4)"] = lambda r: r["f_lem"] or r["f_pos"]
    targets = {"LP lemma error": lambda r: not r["lem"]["LatinPipe"], "LP POS error": lambda r: not r["pos"]["LatinPipe"],
               "best-combo lemma error": lambda r: not r["lem"][best["lem"]], "best-combo POS error": lambda r: not r["pos"][best["pos"]]}
    if "las" in rr[0]:
        targets["LP LAS error"] = lambda r: not r["las"]["LatinPipe"]
        targets["best-combo LAS error"] = lambda r: not r["las"][best["las"]]
        targets["LP any error (lemma|POS|LAS)"] = lambda r: (not r["lem"]["LatinPipe"]) or (not r["pos"]["LatinPipe"]) or (not r["las"]["LatinPipe"])
    else:
        targets["LP any error (lemma|POS)"] = lambda r: (not r["lem"]["LatinPipe"]) or (not r["pos"]["LatinPipe"])
    n = len(rr)
    for fn, ff in flagdefs.items():
        fl = [ff(r) for r in rr]
        e = {"flagged_share": sum(fl) / n, "targets": {}}
        for tn, tf in targets.items():
            er = [tf(r) for r in rr]
            tp = sum(1 for a, b in zip(fl, er) if a and b)
            e["targets"][tn] = {"base_error": sum(er) / n, "precision": tp / max(1, sum(fl)), "recall": tp / max(1, sum(er)),
                                "error_rate_unflagged": sum(1 for a, b in zip(fl, er) if (not a) and b) / max(1, n - sum(fl))}
        out["flags"][fn] = e
    return out


results = {}
specs = [("agdt_prose_heldout", "LP-test, held out for LP+LatinCy+Stanza (Collatinus LASLA-exposed)", lambda t: t["ho"]["lp"] and t["ho"]["latincy"] and t["ho"]["stanza"]),
         ("agdt_prose_heldout", "LP-test, held out for all four (Collatinus clean)", lambda t: t["ho"]["lp"] and t["ho"]["latincy"] and t["ho"]["stanza"] and t["ho"]["colla"]),
         ("proiel_att_test", "held out for all four", lambda t: all(t["ho"][p] for p in ORDER)),
         ("proiel_bg_test", "held out for LP+LatinCy+Stanza (Collatinus LASLA-exposed)", lambda t: t["ho"]["lp"] and t["ho"]["latincy"] and t["ho"]["stanza"])]
cache = {}
for name, lab, sel in specs:
    S = cache.get(name) or Set(name)
    cache[name] = S
    rows = build(S, sel, ORDER)
    key = "%s | %s" % (name, lab)
    results[key] = {"all": analyse(S, rows, False), "nopunct": analyse(S, rows, True) if S.space == "agdt" else None}
json.dump(results, open("ens.json", "w"), indent=1)


def f(d):
    return "%.1f (%+.1f [%+.1f,%+.1f])" % (100 * d["a"], 100 * d["diff"], 100 * d["lo"], 100 * d["hi"])


md = []
for key, v in results.items():
    for mode in ("all", "nopunct"):
        a = v[mode]
        if not a:
            continue
        md.append("\n**%s, %s tokens (n=%d, %d sentences).** acc (diff to LatinPipe [95%% CI]); best implementable combo per field: %s" % (key, mode, a["n"], a["sentences"], a["best"]))
        md += ["", "| field | system | acc |", "|---|---|---|"]
        for field, sysd in a["systems"].items():
            for nm, d in sysd.items():
                md.append("| %s | %s | %s |" % (field, nm, f(d)))
        md += ["", "| lemma swap vs LP | swapped (share of tok) | donor POS != final POS (share of swaps) | incoherent share of tokens | swaps fixing LP error | swaps breaking LP-correct |", "|---|---|---|---|---|---|"]
        for nm, c in a["coherence"].items():
            md.append("| %s | %.1f%% (%d) | %.1f%% | %.1f%% | %d | %d |" % (nm, 100 * c["swapped"], c["swapped_n"], 100 * (c["donor_pos_disagrees_with_final_pos_share_of_swaps"] or 0), 100 * c["incoherent_share_of_tokens"], c["swaps_fixing_LP_error"], c["swaps_breaking_LP_correct"]))
        md += ["", "| flag | flagged share | target | base error | precision | recall | error rate among unflagged |", "|---|---|---|---|---|---|---|"]
        for fn, e in a["flags"].items():
            for tn, t in e["targets"].items():
                md.append("| %s | %.1f%% | %s | %.1f%% | %.1f%% | %.1f%% | %.1f%% |" % (fn, 100 * e["flagged_share"], tn, 100 * t["base_error"], 100 * t["precision"], 100 * t["recall"], 100 * t["error_rate_unflagged"]))
open("ens.md", "w").write("\n".join(md))
print(len(md))

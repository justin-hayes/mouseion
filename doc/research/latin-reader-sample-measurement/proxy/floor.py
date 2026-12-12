"""Item 1: like-for-like floor vs LatinPipe, paired sentence bootstrap. Writes floor.json and floor.md (aggregates only)."""
import json
from lib import *

SUBSET = json.load(open(R + "/llm/subset.json"))
out = {"intersect": {}, "subset": {}}
md = []
METRICS = {"agdt": ["lemma", "lemma_alias", "pos", "uas", "las", "las_base", "las_co"], "ud": ["lemma", "lemma_alias", "pos", "upos"]}
SUBM = {"agdt": ["lemma", "pos", "uas", "las", "las_base"], "ud": ["lemma", "pos", "upos"]}


def cell(d, f=100):
    if d is None:
        return "-"
    return "%.1f (%+.1f [%+.1f,%+.1f]) %s" % (d["a"] * f, d["diff"] * f, d["lo"] * f, d["hi"] * f, "")


def run(S, sel, pipes, metrics, nopunct=False, ref="lp"):
    res = {}
    for p in pipes:
        res[p] = {}
        for mname in metrics:
            if p == "colla" and mname in ("uas", "las", "las_base", "las_co"):
                continue
            f = M(mname)
            rows = []
            for t in S.toks:
                if not sel(t, p) or (nopunct and t["punct"]):
                    continue
                ap, oa = f(t[p]["r"])
                ar, ob = f(t[ref]["r"])
                if not (ap and ar) or oa is None or ob is None:
                    continue
                rows.append((t["s"], oa, ob))
            d = boot_diff(rows)
            res[p][mname] = d
    return res


for name in SETS:
    S = Set(name)
    sp = S.space
    for npn in (False, True):
        if npn and sp != "agdt":
            continue
        key = name + ("|nopunct" if npn else "")
        out["intersect"][key] = {}
        # pairwise intersection with LatinPipe held-out
        sel = lambda t, p: t["ho"][p] and t["ho"]["lp"]
        res = run(S, sel, ["lp", "latincy", "stanza", "colla"] + (["latincy_fx", "stanza_fx"] if sp == "agdt" else []), METRICS[sp], npn)
        if sp == "agdt":
            for p in ("latincy_fx", "stanza_fx"):
                res[p] = {k: v for k, v in res[p].items() if k in ("uas", "las", "las_base", "las_co")}
        # Collatinus: also LP-held-out tokens regardless of LASLA exposure (reference only)
        sel2 = lambda t, p: t["ho"]["lp"]
        resx = run(S, sel2, ["colla"], METRICS[sp], npn)
        out["intersect"][key] = {"heldout_both": res, "colla_exposed_all_lp_heldout": resx["colla"]}
        ntok = {p: sum(1 for t in S.toks if t["ho"][p] and t["ho"]["lp"] and not (npn and t["punct"])) for p in list(PIPES) + ["latincy_fx", "stanza_fx"]}
        out["intersect"][key]["n_tokens"] = ntok
    # LLM subset
    if name in SUBSET:
        idx = set(SUBSET[name]["indices"])
        pos = {s: k for k, s in enumerate(SUBSET[name]["indices"])}
        L = {}
        for l in open(R + "/llm/%s.pertoken.jsonl" % name):
            r = json.loads(l)
            L[(SUBSET[name]["indices"][r["s"]], r["id"])] = r
        for t in S.toks:
            t["llm"] = {"r": L.get((t["s"], t["id"]))}
        sub = {}
        for npn in (False, True):
            if npn and sp != "agdt":
                continue
            ss = {}
            for p in ["lp", "latincy", "stanza", "colla", "llm"]:
                ss[p] = {}
                for mname in SUBM[sp]:
                    if p == "colla" and mname in ("uas", "las", "las_base"):
                        continue
                    f = M(mname)
                    rows = []
                    for t in S.toks:
                        if t["s"] not in idx or (npn and t["punct"]):
                            continue
                        ap, oa = f(t[p]["r"])
                        ar, ob = f(t["lp"]["r"])
                        if not (ap and ar) or oa is None or ob is None:
                            continue
                        rows.append((t["s"], oa, ob))
                    ss[p][mname] = boot_diff(rows)
            sub["nopunct" if npn else "all"] = ss
        sub["heldout_share"] = {p: sum(1 for t in S.toks if t["s"] in idx and t["ho"][p]) / sum(1 for t in S.toks if t["s"] in idx) for p in PIPES}
        sub["n_tokens"] = sum(1 for t in S.toks if t["s"] in idx)
        out["subset"][name] = sub
json.dump(out, open(A + "/floor.json", "w"), indent=1)


def tab(title, res, metrics, ntok=None):
    L = ["", "**%s**" % title, "", "| pipeline | n tok | " + " | ".join(metrics) + " |", "|---|---|" + "---|" * len(metrics)]
    for p in res:
        n = ntok[p] if ntok else next((d["n"] for d in res[p].values() if d), "")
        L.append("| %s | %s | " % (NAME[p], n) + " | ".join(cell(res[p].get(m)) if res[p].get(m) else "n/a" for m in metrics) + " |")
    return L


for key, v in out["intersect"].items():
    nm = key.split("|")[0]
    sp = SPACE[nm]
    md += tab("%s%s: tokens held out for both the pipeline and LatinPipe. cell = pipeline acc (diff to LatinPipe [95%% CI])" % (key, ""), v["heldout_both"], METRICS[sp], v["n_tokens"])
    md += tab("%s: Collatinus on ALL LatinPipe-held-out tokens (LASLA-exposed, reference only)" % key, {"colla": v["colla_exposed_all_lp_heldout"]}, METRICS[sp])
for nm, v in out["subset"].items():
    sp = SPACE[nm]
    md.append("\n**LLM subset `%s`** (%d tokens; held-out share of subset: %s)" % (nm, v["n_tokens"], ", ".join("%s %.0f%%" % (NAME[p], 100 * v["heldout_share"][p]) for p in PIPES)))
    md += tab("subset %s, all tokens" % nm, v["all"], SUBM[sp])
    if "nopunct" in v:
        md += tab("subset %s, nopunct" % nm, v["nopunct"], SUBM[sp])
open(A + "/floor.md", "w").write("\n".join(md))
# verdict table
vt = ["", "| set | pipeline | lemma | POS (letter) | LAS |", "|---|---|---|---|---|"]
for key, v in out["intersect"].items():
    if "nopunct" in key:
        continue
    for p in ("stanza", "latincy", "colla"):
        r = v["heldout_both"][p]
        vt.append("| %s | %s (n=%d) | %s | %s | %s |" % (key, NAME[p], v["n_tokens"][p], verdict(r.get("lemma")), verdict(r.get("pos")), verdict(r.get("las")) if "las" in r else "n/a"))
open(A + "/floor_verdicts.md", "w").write("\n".join(vt))
print("\n".join(vt))

vt2 = ["", "| LLM subset | pipeline | lemma | POS (letter) | UPOS (native/derived) | LAS |", "|---|---|---|---|---|---|"]
for nm, v in out["subset"].items():
    for p in ("latincy", "stanza", "colla", "llm"):
        r = v["all"][p]
        vt2.append("| %s (%d tok) | %s | %s | %s | %s | %s |" % (nm, v["n_tokens"], NAME[p], verdict(r.get("lemma")), verdict(r.get("pos")), verdict(r.get("upos")) if "upos" in r else "n/a", verdict(r.get("las")) if "las" in r else "n/a"))
open(A + "/floor_verdicts_subset.md", "w").write("\n".join(vt2))
print("\n".join(vt2))

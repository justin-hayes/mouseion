import json
from lib import *
F = json.load(open("floor.json")); E = json.load(open("ens.json")); X = json.load(open("ensscore.json"))
def cell(d):
    if d is None: return "-"
    if d["diff"] == 0 and d["lo"] == 0 and d["hi"] == 0: return "%.1f (base)" % (100 * d["a"])
    return "%.1f (%+.1f [%+.1f,%+.1f]) **%s**" % (100 * d["a"], 100 * d["diff"], 100 * d["lo"], 100 * d["hi"], verdict(d))
L = []
for name, ekey in (("agdt_prose_heldout", [k for k in E if k.startswith("agdt") and "LASLA-exposed" in k][0]), ("proiel_att_test", [k for k in E if k.startswith("proiel_att")][0])):
    e = E[ekey]["all"]["systems"]; fl = F["intersect"][name]["heldout_both"]; x = X[name]["res"]["LP+LatinCy held-out"]["ens vs lp"]
    n = E[ekey]["all"]["n"]
    sp = SPACE[name]
    L += ["", "**%s**, tokens held out for LatinPipe+LatinCy(+Stanza) (n=%d); Stanza/Collatinus on their intersection with LatinPipe (n in `floor.md`; Collatinus %s). Cell = acc (diff to LatinPipe [95%% CI]) verdict." % (name, n, "679 tokens, LASLA-clean" if sp == "agdt" else "3,116, clean"), "",
          "| system | lemma | POS letter | LAS |", "|---|---|---|---|"]
    def row(lab, lem, pos, las):
        L.append("| %s | %s | %s | %s |" % (lab, cell(lem) if lem else "-", cell(pos) if pos else "-", cell(las) if las else "-"))
    row("LatinPipe (base)", e["lem"]["LatinPipe"], e["pos"]["LatinPipe"], e["las"]["LatinPipe"] if "las" in e else None)
    f = fl
    row("LatinCy trf (own)", e["lem"]["LatinCy"], e["pos"]["LatinCy"], e["las"]["LatinCy+AuxK"] if "las" in e else None)
    row("Stanza perseus", f["stanza"]["lemma"], f["stanza"]["pos"], f["stanza_fx"]["las"] if "stanza_fx" in f else None)
    row("Collatinus", f["colla"]["lemma"], f["colla"]["pos"], None)
    row("A: LatinPipe + LatinCy lemma", e["lem"]["A: LP + LatinCy lemma"], e["pos"]["LatinPipe"], e["las"]["LatinPipe"] if "las" in e else None)
    row("B4: lemma majority of 4", e["lem"]["B4: lemma majority LP/LatinCy/Stanza/Colla"], None, None)
    row("B2: LatinCy lemma unless LP+Stanza agree", e["lem"]["B2: LatinCy lemma, overridden when LP+Stanza agree"], None, None)
    row("C2b: POS majority of LP/LatinCy/Stanza", None, e["pos"]["C2b: POS majority LP/LatinCy/Stanza"], None)
    if "las" in e: row("C3: head majority of LP/LatinCy/Stanza", None, None, e["las"]["C3: head majority LP/LatinCy/Stanza (LP tiebreak)"])
    row("**Ensemble: LatinPipe + LLM adjudication of flagged tokens**", x["lemma"], x["pos"], x.get("las"))
    row("oracle (any tool right, not implementable)", e["lem"]["oracle (any of 4 right)"], e["pos"]["oracle (any of 4 right)"], e["las"]["oracle (any of 3 right)"] if "las" in e else None)
    # ens vs A
    xa = X[name]["res"]["LP+LatinCy held-out"]["ens vs A"]
    L.append("")
    L.append("Ensemble vs best no-LLM combination (A: LatinPipe + LatinCy lemma), diff [95%% CI]: lemma %+.1f [%+.1f,%+.1f]; POS %+.1f [%+.1f,%+.1f]; full postag %+.1f [%+.1f,%+.1f]%s." % (
        *(100 * xa["lemma"][k] for k in ("diff", "lo", "hi")), *(100 * xa["pos"][k] for k in ("diff", "lo", "hi")), *(100 * xa["postag"][k] for k in ("diff", "lo", "hi")),
        "; LAS %+.1f [%+.1f,%+.1f]" % tuple(100 * xa["las"][k] for k in ("diff", "lo", "hi")) if "las" in xa else ""))
L.append("\nLLM-own annotation (Claude, no tools) on its subset, for the table's last row: see section 1 (agdt subset 940 tok: lemma +1.2 [-0.8,+3.3] no worse, POS letter -3.7 WORSE, LAS -16.0 WORSE; att subset: lemma +5.5 better, POS +0.7 no worse).")
open("final_table.md", "w").write("\n".join(L)); print("\n".join(L))

"""Item 2b: where do LatinCy/Stanza lose LAS on agdt_prose_heldout (LP-test part, nonpunct and punct)? aggregates only."""
import json, collections
from lib import *
S = Set("agdt_prose_heldout")
KEY = {"latincy": "latincy_fx", "stanza": "stanza_fx"}
GRP = {"punct (AuxK/AuxX/AuxG)": {"AuxK", "AuxX", "AuxG"}, "structure (AuxP/AuxC/COORD/APOS)": {"AuxP", "AuxC", "COORD", "APOS"},
       "core (PRED/SBJ/OBJ/PNOM/OCOMP)": {"PRED", "SBJ", "OBJ", "PNOM", "OCOMP"}, "ATR": {"ATR"}, "ADV": {"ADV"},
       "other (AuxY/AuxZ/AuxV/ExD/ATV/...)": None}
def grp(rel):
    b = sc.split_rel(rel, "agdt")[0]
    for g, s in GRP.items():
        if s and b in s: return g
    return "other (AuxY/AuxZ/AuxV/ExD/ATV/...)"
sel = [t for t in S.toks if t["ho"]["lp"] and t["ho"]["latincy"]]
out = {"n": len(sel)}
rows = collections.defaultdict(lambda: collections.defaultdict(lambda: [0, 0, 0]))
sysrecs = {}
for p in ("lp", "latincy", "stanza"):
    for t in sel:
        r = t[KEY.get(p, p)]["r"]; g = grp(r["deprel_gold"])
        e = rows[g][p]; e[0] += 1; e[1] += r["head_ok"]; e[2] += r["las_ok"]
# ceiling (same docs, UD-Perseus gold converted + AuxK fix)
_info = json.load(open("ceil/info.json"))
_six = {"phi0448.phi001", "phi0474.phi013", "phi0631.phi001", "phi1221.phi007", "phi1348.abo012", "phi1351.phi005"}
cr = [json.loads(l) for l in open("ceil/pt_fix.jsonl")]
cr = [r for r in cr if _info[r["s"]][0] in _six]
for r in cr:
    e = rows[grp(r["deprel_gold"])]["ceil"]; e[0] += 1; e[1] += r["head_ok"]; e[2] += r["las_ok"]
tab = ["| gold relation group | share of tokens | LP UAS/LAS | LatinCy UAS/LAS | Stanza UAS/LAS | converter ceiling UAS/LAS (UD-Perseus gold, same docs) |", "|---|---|---|---|---|---|"]
for g in GRP:
    d = rows[g]
    f = lambda k: "%.0f / %.0f" % (100 * d[k][1] / d[k][0], 100 * d[k][2] / d[k][0])
    tab.append("| %s | %.0f%% | %s | %s | %s | %s |" % (g, 100 * d["lp"][0] / len(sel), f("lp"), f("latincy"), f("stanza"), f("ceil")))
out["groups_md"] = tab
# LAS-error mass by group per system, as percentage points of all tokens
mass = ["| system | total LAS loss (pts) | " + " | ".join(GRP) + " |", "|---|---|" + "---|" * len(GRP)]
for p in ("lp", "latincy", "stanza"):
    tot = sum(rows[g][p][0] - rows[g][p][2] for g in GRP)
    mass.append("| %s | %.1f | " % (NAME[p], 100 * tot / len(sel)) + " | ".join("%.1f" % (100 * (rows[g][p][0] - rows[g][p][2]) / len(sel)) for g in GRP) + " |")
tc = sum(1 for _ in cr); 
mass.append("| converter ceiling (own tokens) | %.1f | " % (100 * sum(rows[g]["ceil"][0] - rows[g]["ceil"][2] for g in GRP) / tc) + " | ".join("%.1f" % (100 * (rows[g]["ceil"][0] - rows[g]["ceil"][2]) / tc) for g in GRP) + " |")
out["mass_md"] = mass
# top confusions on base relation (head right, label wrong) and head-wrong share
def conf(p, n=10):
    c = collections.Counter(); hw = 0; lw = 0
    for t in sel:
        r = t[KEY.get(p, p)]["r"]
        if not r["head_ok"]: hw += 1
        elif not r["deprel_base_ok"]:
            lw += 1; c[(sc.split_rel(r["deprel_gold"], "agdt")[0], sc.split_rel(r["deprel_sys"], "agdt")[0])] += 1
    return hw / len(sel), lw / len(sel), c.most_common(n)
out["conf"] = {}
for p in ("lp", "latincy", "stanza"):
    hw, lw, c = conf(p)
    out["conf"][p] = {"head_wrong": hw, "head_right_label_wrong": lw, "top": [("%s>%s" % k, v) for k, v in c]}
# ceiling confusions
c = collections.Counter(); 
for r in cr:
    if r["head_ok"] and not r["deprel_base_ok"]: c[(sc.split_rel(r["deprel_gold"], "agdt")[0], sc.split_rel(r["deprel_sys"], "agdt")[0])] += 1
out["conf"]["ceil"] = {"head_wrong": sum(1 for r in cr if not r["head_ok"]) / len(cr), "head_right_label_wrong": sum(c.values()) / len(cr), "top": [("%s>%s" % k, v) for k, v in c.most_common(10)]}
# converted-relation inventory per 1000 tokens: LatinCy native UD labels vs UD-Perseus gold labels
def inv(path, skip_punct=False):
    c = collections.Counter(); n = 0
    for s in sc.read(path):
        for t in s["toks"]:
            c[t[7]] += 1; n += 1
    return {k: round(1000 * v / n, 1) for k, v in c.items()}, n
lc, nlc = inv(R + "/latincy_trf/agdt_prose_heldout.ud.conllu")
st, nst = inv(R + "/stanza_perseus/agdt_prose_heldout.ud.conllu")
ug, nug = inv(P + "/gold/src/UD_Latin-Perseus/la_perseus-ud-test.conllu")
keys = sorted(set(lc) | set(st) | set(ug), key=lambda k: -(ug.get(k, 0) + lc.get(k, 0)))
out["inventory"] = {k: [ug.get(k, 0), lc.get(k, 0), st.get(k, 0)] for k in keys}
inv_md = ["| UD relation | UD-Perseus test gold /1000 tok | LatinCy output /1000 | Stanza output /1000 |", "|---|---|---|---|"]
for k in keys[:30]:
    inv_md.append("| %s | %s | %s | %s |" % (k, ug.get(k, 0), lc.get(k, 0), st.get(k, 0)))
out["inv_md"] = inv_md
json.dump(out, open("decomp.json", "w"), indent=1, ensure_ascii=False)
print("\n".join(tab)); print("\n".join(mass))
for p, v in out["conf"].items(): print(p, round(v["head_wrong"]*100,1), round(v["head_right_label_wrong"]*100,1), v["top"][:6])
print("\n".join(inv_md))

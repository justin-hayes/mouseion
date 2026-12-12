"""Build the human review packets for #3867: six sentence groups, one starting point each."""
import json
import os
import re

W = os.path.expanduser("~/.cache/scratch/wf3857")
S = json.load(open(f"{W}/src/sample.json"))


def read_conllu(path):
    sents, cur, meta = {}, [], []
    for ln in open(path, encoding="utf-8"):
        ln = ln.rstrip("\n")
        if ln.startswith("#"):
            meta.append(ln)
        elif not ln:
            if cur:
                sid = next(m.split("= ", 1)[1] for m in meta if m.startswith("# sent_id"))
                sents[sid] = (meta, cur)
            cur, meta = [], []
        else:
            cur.append(ln.split("\t"))
    if cur:
        sid = next(m.split("= ", 1)[1] for m in meta if m.startswith("# sent_id"))
        sents[sid] = (meta, cur)
    return sents


GROUPS = {
    "A": ("d", "from scratch", None),
    "B": ("b", "pick from dictionary candidates (route-b/worksheet_b.md)", None),
    "C": ("c", "correct the LLM proposal", f"{W}/route-c/proposal.conllu"),
    "D": ("a/scheme A", "correct LatinCy trf output converted to AGDT", f"{W}/route-a/out/latincy_trf_agdt.conllu"),
    "E": ("a/scheme B", "step 1: correct LatinCy trf native UD; step 2: correct the AGDT converted from your step-1 file",
          f"{W}/route-a/out/latincy_trf.conllu"),
    "F": ("a/scheme A, no conversion", "correct LatinPipe's AGDT output", f"{W}/route-a/out/latinpipe.conllu"),
}

# balance six groups by token count, longest sentence first
tot = {g: 0 for g in GROUPS}
asg = {}
for s in sorted(S, key=lambda s: -len(s["tokens"])):
    g = min(GROUPS, key=lambda g: (tot[g], g))
    asg[s["sent_id"]] = g
    tot[g] += len(s["tokens"])
json.dump(asg, open(f"{W}/src/groups.json", "w"), indent=1)

skel = read_conllu(f"{W}/src/sample.conllu")
os.makedirs(f"{W}/gold", exist_ok=True)
ws_b = open(f"{W}/route-b/worksheet_b.md", encoding="utf-8").read()
for g, (route, how, src) in GROUPS.items():
    sids = [s["sent_id"] for s in S if asg[s["sent_id"]] == g]
    data = read_conllu(src) if src else skel
    with open(f"{W}/gold/{g}.conllu", "w", encoding="utf-8") as f:
        for sid in sids:
            meta, rows = data[sid] if sid in data else skel[sid]
            smeta, srows = skel[sid]
            assert [r[1] for r in rows] == [r[1] for r in srows], (g, sid)
            f.write("\n".join(smeta) + "\n")
            for r in rows:
                if src is None:
                    r = r[:2] + ["_"] * 7 + ["_"]
                r = r[:9] + [srows[int(r[0]) - 1][9]]  # keep skeleton MISC (SpaceAfter) only
                f.write("\t".join(r) + "\n")
            f.write("\n")
    if g == "B":
        parts = re.split(r"(?m)^## ", ws_b)
        keep = [parts[0]] + ["## " + p for p in parts[1:] if p.split("\n", 1)[0].strip() in sids]
        open(f"{W}/gold/B_candidates.md", "w", encoding="utf-8").write("".join(keep))
    print(g, route, tot[g], "tokens", len(sids), "sentences")

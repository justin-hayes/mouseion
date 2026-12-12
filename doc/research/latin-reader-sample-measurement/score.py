"""Score every route against the human gold for #3867 (run once gold/*.conllu are reviewed).

Gold = gold/{A,B,C,D,F}.conllu + gold/E_agdt.conllu (step 2 of group E). Each gold file's
sentences must carry `# reviewed = yes` to count. Timings come from gold/TIMINGS.json:
{"A": minutes, ..., "E_ud": minutes, "E_agdt": minutes}.
All routes are scored in AGDT space; UD routes are converted with ud2agdt/ud2agdt.py first.
Headline per route = sentences NOT in the group whose review started from that route (unanchored).
"""
import json
import os
import re
import subprocess
import sys
import unicodedata

W = os.path.expanduser("~/.cache/scratch/wf3857")
GOLD = os.environ.get("WF_GOLD", f"{W}/gold")
sys.path.insert(0, W)
from build_gold import read_conllu  # noqa: E402

ROUTES = {  # name: (path, needs conversion, anchored group)
    "LatinCy lg": (f"{W}/route-a/out/latincy_lg.conllu", True, None),
    "LatinCy trf": (f"{W}/route-a/out/latincy_trf.conllu", True, "D"),
    "Stanza perseus": (f"{W}/route-a/out/stanza_perseus.conllu", True, None),
    "LatinPipe": (f"{W}/route-a/out/latinpipe.conllu", False, "F"),
    "LLM (Claude)": (f"{W}/route-c/proposal.conllu", False, "C"),
}
POS = ["pos", "person", "number", "tense", "mood", "voice", "gender", "case", "degree"]


def norm_lemma(x):
    x = unicodedata.normalize("NFD", x or "")
    x = "".join(c for c in x if not unicodedata.combining(c)).lower()
    x = re.sub(r"[\d#_]+$", "", x.split(",")[0].strip())
    return x.replace("j", "i").replace("v", "u")


def is_word(form):
    return bool(re.match(r"\w", form))


def load_gold():
    gold, groups = {}, {}
    for g in "ABCDEF":
        p = f"{GOLD}/{'E_agdt' if g == 'E' else g}.conllu"
        if not os.path.exists(p):
            continue
        for sid, (meta, rows) in read_conllu(p).items():
            if "# reviewed = yes" in meta:
                gold[sid], groups[sid] = rows, g
    return gold, groups


def convert(path):
    out = path.replace(".conllu", "_agdt_scored.conllu")
    subprocess.run([sys.executable, f"{W}/ud2agdt/ud2agdt.py", path, out], check=True, capture_output=True)
    return out


def score(pred, gold, sids):
    c = {k: 0 for k in ["words", "lemma", "xpos", "toks", "head", "las"] + POS}
    for sid in sids:
        for pr, gr in zip(pred[sid][1], gold[sid]):
            c["toks"] += 1
            c["head"] += pr[6] == gr[6]
            c["las"] += pr[6] == gr[6] and pr[7] == gr[7]
            if not is_word(gr[1]):
                continue
            c["words"] += 1
            c["lemma"] += norm_lemma(pr[2]) == norm_lemma(gr[2])
            px, gx = (pr[4] + "-" * 9)[:9], (gr[4] + "-" * 9)[:9]
            c["xpos"] += px == gx
            for i, k in enumerate(POS):
                c[k] += px[i] == gx[i]
    pct = lambda k, d: round(100 * c[k] / c[d], 1) if c[d] else None  # noqa: E731
    return {"words": c["words"], "lemma": pct("lemma", "words"), "postag_exact": pct("xpos", "words"),
            **{k: pct(k, "words") for k in POS}, "UAS": pct("head", "toks"), "LAS": pct("las", "toks")}


def route_b(gold, sids):
    cands = {(j["sent_id"], j["id"]): j for j in map(json.loads, open(f"{W}/route-b/candidates.jsonl"))}
    res = {}
    for tool in ["whitaker", "pycollatinus", "morpheus", "collatinus_tagger"]:
        n = hit = 0
        for sid in sids:
            for gr in gold[sid]:
                if not is_word(gr[1]):
                    continue
                j = cands.get((sid, int(gr[0])))
                if j is None:
                    continue
                n += 1
                v = j["tool"].get(tool)
                v = [v] if isinstance(v, dict) else (v or [])
                keys = set()
                for x in v:
                    ln = x.get("lemma_norm") or x.get("lemma") or ""
                    keys |= {norm_lemma(y) for y in (ln if isinstance(ln, list) else [ln])}
                hit += norm_lemma(gr[2]) in keys
        res[tool] = round(100 * hit / n, 1) if n else None
    return res


def main():
    gold, groups = load_gold()
    allsids = list(gold)
    report = {"gold_sentences": len(gold), "gold_tokens": sum(len(r) for r in gold.values()), "routes": {}}
    for name, (path, conv, anchor) in ROUTES.items():
        pred = read_conllu(convert(path) if conv else path)
        un = [s for s in allsids if groups[s] != anchor]
        report["routes"][name] = {"all": score(pred, gold, allsids), "unanchored": score(pred, gold, un)}
    un_b = [s for s in allsids if groups[s] != "B"]
    report["route_b_gold_lemma_in_candidates"] = {"all": route_b(gold, allsids), "unanchored": route_b(gold, un_b)}
    # scheme B: LatinCy trf native UD vs the human's UD (group E step 1)
    p = f"{GOLD}/E_ud.conllu"
    if os.path.exists(p):
        g_ud = read_conllu(p)
        pred = read_conllu(ROUTES["LatinCy trf"][0])
        n = lem = upos = feats = head = las = toks = 0
        for sid, (_, rows) in g_ud.items():
            for pr, gr in zip(pred[sid][1], rows):
                toks += 1
                head += pr[6] == gr[6]
                las += pr[6] == gr[6] and pr[7] == gr[7]
                if is_word(gr[1]):
                    n += 1
                    lem += norm_lemma(pr[2]) == norm_lemma(gr[2])
                    upos += pr[3] == gr[3]
                    feats += pr[5] == gr[5]
        report["scheme_B_latincy_trf_vs_E_ud"] = {k: round(100 * v / d, 1) for k, v, d in
                                                  [("lemma", lem, n), ("UPOS", upos, n), ("FEATS", feats, n),
                                                   ("UAS", head, toks), ("LAS", las, toks)]}
    t = f"{GOLD}/TIMINGS.json"
    if os.path.exists(t):
        tm = json.load(open(t))
        ntok = {g: sum(len(gold[s]) for s in gold if groups[s] == g) for g in "ABCDEF"}
        ntok["E_ud"] = ntok["E_agdt"] = ntok["E"]
        report["minutes_per_100_tokens"] = {g: round(100 * m / ntok[g], 1) for g, m in tm.items() if ntok.get(g)}
    json.dump(report, open(f"{W}/score.json", "w"), indent=1, ensure_ascii=False)
    print(json.dumps(report, indent=1, ensure_ascii=False))


if __name__ == "__main__":
    main()

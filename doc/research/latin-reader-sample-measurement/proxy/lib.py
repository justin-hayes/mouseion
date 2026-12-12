"""Shared helpers for the Phase 3 analysis. Scratch only: loads gold per-token flags (never written to committed files)."""
import json, random, re, sys, os
P = os.path.expanduser("~/.cache/scratch/wf3857/proxy")
sys.path.insert(0, P)
import score as sc  # noqa: E402

R = P + "/runs"
A = P + "/analysis"
PIPES = ["lp", "latincy", "stanza", "colla"]
NAME = {"lp": "LatinPipe", "latincy": "LatinCy trf", "stanza": "Stanza perseus", "colla": "Collatinus", "latincy_fx": "LatinCy trf +AuxK->root", "stanza_fx": "Stanza +AuxK->root", "llm": "Claude (LLM)"}
SETS = ["agdt_prose_heldout", "proiel_att_test", "proiel_bg_test"]
SPACE = {"agdt_prose_heldout": "agdt", "proiel_att_test": "ud", "proiel_bg_test": "ud"}
FILES = {
    "agdt_prose_heldout": {"lp": R + "/latinpipe/%s.conllu", "latincy": R + "/latincy_trf/%s.agdt.conllu",
                           "stanza": R + "/stanza_perseus/%s.agdt_nativexpos.conllu", "colla": R + "/collatinus/%s.conllu"},
    "ud": {"lp": R + "/latinpipe/%s.conllu", "latincy": R + "/latincy_trf/%s.ud.conllu",
           "stanza": R + "/stanza_perseus/%s.ud.conllu", "colla": R + "/collatinus/%s.conllu"},
}
ALIAS = sc.ALIAS


def heldout(pipe, m, space):
    g = m.get
    if pipe == "lp":
        if space == "agdt":
            return g("mou_lp_split") == "test" and g("mou_ov_lp_train") == "0"
        return g("mou_ov_lp_train") == "0"
    if pipe == "stanza":
        return (g("mou_udp_split", "none") != "train" or space == "ud") and g("mou_ov_udp_train") == "0"
    if pipe == "latincy":
        return (g("mou_udp_split", "none") != "train" or space == "ud") and g("mou_ov_udp_train") == "0" and g("mou_ov_ud_trdev") == "0"
    if pipe == "colla":
        return g("mou_ov_lasla") == "0"
    raise KeyError(pipe)


def lkey(x):
    """normalised, alias-folded first alternative"""
    a = sc.lemma_forms(x)[0]
    return ALIAS.get(a, a)


class Set:
    def __init__(self, name):
        self.name = name
        self.space = SPACE[name]
        self.G = sc.read(P + "/gold/%s.conllu" % name)
        self.sys = {}
        for p in PIPES:
            path = (FILES[name] if self.space == "agdt" else FILES["ud"])[p] % name
            self.sys[p] = sc.read(path)
        self.toks = []  # one dict per token, file order
        pipes = list(PIPES)
        if self.space == "agdt":
            for p, f in (("latincy_fx", A + "/fix/latincy.conllu"), ("stanza_fx", A + "/fix/stanza.conllu")):
                self.sys[p] = sc.read(f)
                pipes.append(p)
        pt = {p: [json.loads(l) for l in open("%s/pt/%s_%s.jsonl" % (A, p, name))] for p in pipes}
        i = 0
        for si, g in enumerate(self.G):
            m = g["meta"]
            for ti, gt in enumerate(g["toks"]):
                t = {"i": i, "s": si, "id": int(gt[0]), "form": gt[1], "meta": m, "space": self.space}
                t["ho"] = {p: heldout(p, m, self.space) for p in PIPES}
                t["ho"]["latincy_fx"] = t["ho"]["latincy"]
                t["ho"]["stanza_fx"] = t["ho"]["stanza"]
                for p in pipes:
                    st = self.sys[p][si]["toks"][ti]
                    r = pt[p][i]
                    assert r["s"] == si and r["id"] == int(gt[0]), (p, i)
                    canon = sc.token_canon(st, self.space, "sys")[0] or {"pos": None}
                    t[p] = {"lemma": st[2], "lkey": lkey(st[2]), "pos": canon["pos"], "xpos": st[4], "upos": st[3],
                            "head": st[6], "rel": st[7], "r": r}
                r0 = pt["lp"][i]
                t["punct"] = r0["punct"]
                t["lgold"] = lkey(r0["lemma_gold"])
                t["relgold"] = r0.get("deprel_gold")
                t["headgold"] = r0.get("head_gold")
                self.toks.append(t)
                i += 1


# ---------------------------------------------------------------- metrics: token -> (applicable, ok) using the pipeline's per-token record
def M(name):
    def f(r):
        if name == "lemma":
            return True, r["lemma_norm_ok"]
        if name == "lemma_alias":
            return True, r["lemma_alias_ok"]
        if name == "pos":
            return True, r["pos_letter_ok"]
        if name == "upos":
            return ("upos_ok" in r), r.get("upos_ok")
        if name == "uas":
            return "head_ok" in r, r.get("head_ok")
        if name == "las":
            return "las_ok" in r, r.get("las_ok")
        if name == "las_base":
            return "head_ok" in r, bool(r.get("head_ok") and r.get("deprel_base_ok"))
        if name == "las_co":
            g = r.get("deprel_gold") or ""
            return g.endswith("_CO") or "_CO" in g, bool(r.get("las_ok"))
        raise KeyError(name)
    return f


def boot_diff(rows, reps=2000, seed=7):
    """rows: list of (sent, a_ok, b_ok). Returns (accA, accB, diff, lo, hi, n). Sentence-level paired bootstrap."""
    by = {}
    for s, a, b in rows:
        e = by.setdefault(s, [0, 0, 0])
        e[0] += 1
        e[1] += 1 if a else 0
        e[2] += 1 if b else 0
    S = list(by.values())
    n = sum(e[0] for e in S)
    if n == 0:
        return None
    ca = sum(e[1] for e in S)
    cb = sum(e[2] for e in S)
    rnd = random.Random(seed)
    k = len(S)
    ds = []
    for _ in range(reps):
        tn = ta = tb = 0
        for _ in range(k):
            e = S[rnd.randrange(k)]
            tn += e[0]
            ta += e[1]
            tb += e[2]
        if tn:
            ds.append((ta - tb) / tn)
    ds.sort()
    lo, hi = ds[int(0.025 * len(ds))], ds[int(0.975 * len(ds)) - 1]
    return {"n": n, "sents": k, "a": ca / n, "b": cb / n, "diff": (ca - cb) / n, "lo": lo, "hi": hi}


def verdict(d, margin=0.02):
    if d is None:
        return "-"
    if d["lo"] > 0:
        return "better"
    if d["hi"] < 0:
        return "worse, within %d pt" % round(margin * 100) if d["lo"] >= -margin else "WORSE"
    if d["lo"] >= -margin:
        return "no worse (>=-%d pt)" % round(margin * 100)
    return "inconclusive"

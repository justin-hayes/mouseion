#!/usr/bin/env python3
"""Throwaway UD -> AGDT converter for harmonised Latin UD (UPOS, FEATS, UD relations).

Usage: ud2agdt.py IN.conllu OUT.conllu

Reads only FORM, LEMMA, UPOS, FEATS, HEAD, DEPREL (never XPOS or MISC). Writes
XPOS = 9-position AGDT postag, FEATS = OLA style (AGDT letter values, keys
Person/Number/Tense/Mood/Voice/Gender/Case/Degree), HEAD/DEPREL in AGDT shape:
function words head their arguments (AuxP, AuxC, COORD, AuxV via copula
inversion), `_CO` on coordinated members, AuxX/AuxK/AuxG punctuation, AuxK and
the clause root attach to 0 (AGDT convention: more than one token can hang on 0).
"""
import sys

# ----------------------------------------------------------------- postag

POS1 = {"NOUN": "n", "PROPN": "n", "VERB": "v", "AUX": "v", "ADJ": "a", "ADV": "d", "PART": "d",
        "ADP": "r", "CCONJ": "c", "SCONJ": "c", "PRON": "p", "DET": "p", "NUM": "m", "INTJ": "e",
        "PUNCT": "u", "X": "x", "SYM": "x"}
CASE = {"Nom": "n", "Gen": "g", "Dat": "d", "Acc": "a", "Abl": "b", "Voc": "v", "Loc": "l"}
GEND = {"Masc": "m", "Fem": "f", "Neut": "n"}
NUM = {"Sing": "s", "Plur": "p"}
MOOD = {"Ind": "i", "Sub": "s", "Imp": "m"}
VFORM = {"Inf": "n", "Part": "p", "Ger": "d", "Gdv": "g", "Sup": "u"}
VOICE = {"Act": "a", "Pass": "p"}
DEG = {"Cmp": "c", "Sup": "s"}


def parse_feats(s):
    if s in ("_", ""):
        return {}
    out = {}
    for kv in s.split("|"):
        if "=" in kv:
            k, v = kv.split("=", 1)
            out[k] = v
    return out


def tense_letter(f):
    t, a = f.get("Tense"), f.get("Aspect")
    if a == "Prosp" or (t == "Fut" and a != "Perf"):
        return "f"
    if t == "Pres":
        return "p"
    if t == "Fut":
        return "t" if a == "Perf" else "f"
    if t == "Pqp":
        return "l"
    if t == "Past":
        return "i" if a == "Imp" else "r"
    if a == "Perf":
        return "r"
    if a == "Imp":
        return "p"
    return "-"


def postag(upos, f, deprel=""):
    p = ["-"] * 9
    p[0] = POS1.get(upos, "-")
    if upos == "DET":
        p[0] = "p" if f.get("PronType") in ("Dem", "Prs") else "a"
    if upos == "PART" and deprel == "discourse":
        p[0] = "c"
    if upos in ("VERB", "AUX"):
        vf = f.get("VerbForm")
        if vf == "Fin" or "Mood" in f:
            p[1] = f.get("Person", "-") if f.get("Person", "-") in ("1", "2", "3") else "-"
            p[4] = MOOD.get(f.get("Mood"), "-")
        elif vf in VFORM:
            p[4] = VFORM[vf]
        gerundive = vf == "Part" and f.get("Aspect") == "Prosp" and f.get("Voice") == "Pass"
        if gerundive:  # UD-Perseus style: gerund and gerundive are Part+Prosp+Pass
            neut_obl = f.get("Gender") == "Neut" and f.get("Number") == "Sing" and f.get("Case") != "Nom"
            p[4] = "d" if neut_obl else "g"
        p[3] = "-" if gerundive else tense_letter(f)
        p[5] = VOICE.get(f.get("Voice"), "-")
        if upos == "AUX" and p[5] == "-":
            p[5] = "a"
    p[2] = NUM.get(f.get("Number"), "-")
    p[6] = GEND.get(f.get("Gender"), "-")
    if upos == "PRON" and p[6] == "-" and "Case" in f and ("Person" in f or f.get("Reflex") == "Yes"):
        p[6] = "m"  # AGDT convention: 1st/2nd person and reflexive pronouns carry a (default masculine) gender
    p[7] = CASE.get(f.get("Case"), "-")
    p[8] = DEG.get(f.get("Degree"), "-")
    return "".join(p)


def ola_feats(tag):
    keys = ["Person", "Number", "Tense", "Mood", "Voice", "Gender", "Case", "Degree"]
    parts = [f"{k}={tag[i + 1]}" for i, k in enumerate(keys) if tag[i + 1] != "-"]
    return "|".join(parts) or "_"


# ------------------------------------------------------------- dependency

NSUBJ = {"nsubj", "nsubj:pass", "csubj", "csubj:pass", "nsubj:outer"}
OBJ = {"obj", "iobj", "ccomp", "obl:arg", "xcomp", "ccomp:pass"}
ATR = {"amod", "nmod", "det", "nummod", "acl", "acl:relcl", "flat", "flat:name", "flat:redup",
       "det:numgov", "nummod:gov", "nmod:poss", "det:predet"}
ADV = {"obl", "advmod", "advcl", "advcl:abs", "advcl:cmp", "advcl:pred", "advmod:tmod", "advmod:lmod",
       "obl:lmod", "obl:tmod", "obl:cmp", "obl:agent", "advmod:cmp"}
# dependents of a copula complement that belong to the copula clause
CLAUSE_DEPS = NSUBJ | {"expl", "vocative", "mark", "aux", "aux:pass", "punct", "parataxis", "discourse",
                       "advmod:neg", "advmod:emph", "advmod:tmod", "advcl", "advcl:abs", "obl", "orphan",
                       "dislocated"}
SHARED_LEFT = NSUBJ | {"advmod", "obl", "advcl", "vocative", "expl", "advmod:neg", "advmod:emph", "discourse"}
FINAL_PUNCT = {".", ";", "?", "!", ":"}
BRACKET = set("()[]{}\"'«»“”‘’")


def convert_sentence(tok, opts=None):
    """tok: list of dicts with form, lemma, upos, feats (dict), head (int), deprel.
    Returns (xpos list, head list, deprel list); ids are 1-based, head 0 = root."""
    o = dict(shared_left=False, lift=True, punct_top=True, advmod_aux=True)
    if opts:
        o.update(opts)
    n = len(tok)
    uh = [0] + [t["head"] for t in tok]          # mutable UD head
    ur = ["root"] + [t["deprel"] for t in tok]   # mutable UD relation
    up = ["X"] + [t["upos"] for t in tok]
    ft = [{}] + [t["feats"] for t in tok]
    form = [""] + [t["form"] for t in tok]
    lemma = [""] + [t["lemma"] for t in tok]
    rng = range(1, n + 1)

    # ---- T1: copula / passive-auxiliary inversion (sum becomes the head)
    for c in list(rng):
        x = uh[c]
        if x == 0:
            continue
        is_cop = ur[c] == "cop" or (ur[c] == "aux:pass" and ft[x].get("VerbForm") == "Part")
        if not is_cop:
            continue
        deps = [d for d in rng if uh[d] == x and d != c]
        uh[c], ur[c] = uh[x], ur[x]
        uh[x], ur[x] = c, "pnom"
        for d in deps:
            r = ur[d]
            move = r in CLAUSE_DEPS
            if r in ("advmod", "advmod:lmod") and up[x] in ("NOUN", "PROPN", "PRON"):
                move = True
            if r == "conj" and (up[d] in ("VERB", "AUX") or any(uh[e] == d and ur[e] in ("cop", "aux:pass") for e in rng)):
                move = True
            if r == "cc" and not any(uh[e] == x and ur[e] == "conj" for e in rng):
                move = True
            if move:
                uh[d] = c

    # ---- function labels from UD relation
    base = [""] * (n + 1)

    def func(i):
        if base[i]:
            return base[i]
        r, h = ur[i], uh[i]
        if r == "root":
            lab = "PRED"
        elif r == "pnom":
            lab = "PNOM"
        elif r in NSUBJ:
            lab = "SBJ"
        elif r == "xcomp":
            vf = ft[i].get("VerbForm")
            if up[i] in ("VERB", "AUX") and vf == "Inf":
                lab = "OBJ"
            elif vf == "Part":
                lab = "ATV"
            elif h and up[h] in ("VERB", "AUX") and lemma[h].startswith("sum"):
                lab = "PNOM"
            else:
                lab = "OBJ"
        elif r in OBJ:
            lab = "OBJ"
        elif r in ATR:
            lab = "ATR"
        elif r in ADV:
            lab = "ADV"
        elif r in ("advmod:neg", "advmod:emph") and o["advmod_aux"]:
            lab = "AuxZ"
        elif r == "discourse":
            lab = "AuxY"
        elif r in ("vocative", "parataxis", "orphan", "dislocated", "list"):
            lab = "ExD"
        elif r in ("aux", "aux:pass"):
            lab = "AuxV"
        elif r in ("conj", "appos"):
            base[i] = "ATR"  # cycle guard
            lab = func(h) if h else "ATR"
        elif r in ("cc", "mark", "case", "punct"):
            lab = ""
        elif r == "expl":
            lab = "AuxY"
        else:
            lab = "ATR" if up[i] in ("ADJ", "NOUN", "DET") else "ADV"
        base[i] = lab
        return lab

    ahead = [0] * (n + 1)
    arel = [""] * (n + 1)
    for i in rng:
        base[i] = ""
    for i in rng:
        func(i)
    for i in rng:
        ahead[i] = uh[i]
        arel[i] = base[i]

    # ---- T2: coordination (COORD heads its conjuncts)
    coord_of, members_of = {}, {}
    firsts = [i for i in rng if ur[i] != "conj" and any(ur[j] == "conj" and uh[j] == i for j in rng)]
    for x in firsts:
        mem, stack = [x], [x]
        while stack:
            cur = stack.pop()
            for j in rng:
                if uh[j] == cur and ur[j] == "conj" and j not in mem:
                    mem.append(j)
                    stack.append(j)
        mem.sort()
        ccs = [(j, m) for m in mem for j in rng if uh[j] == m and ur[j] == "cc"]
        main = None
        non_first = [c for c in ccs if c[1] != mem[0]]
        if non_first:
            main = min(non_first)[0]
        elif ccs:
            main = min(ccs)[0]
        if main is None:
            for a, m in zip(mem, mem[1:]):
                cand = [p for p in rng if a < p < m and ur[p] == "punct" and form[p] in (",", ";", ":")
                        and uh[p] == m]
                if cand:
                    main = cand[-1]
                    break
        lab = base[x]
        if main is None:
            for m in mem[1:]:
                arel[m] = lab + "_CO"
            arel[x] = lab + "_CO"
            continue
        parent = ahead[x]
        ahead[main], arel[main] = parent, "COORD"
        for m in mem:
            ahead[m], arel[m] = main, lab + "_CO"
        for j, _ in ccs:
            if j != main:
                ahead[j], arel[j] = main, "AuxY"
        coord_of[x], members_of[x] = main, mem
        if o["shared_left"] and up[x] in ("VERB", "AUX"):
            for d in rng:
                if uh[d] == x and d < x and ur[d] in SHARED_LEFT:
                    ahead[d] = main

    group_of = {m: x for x, mem in members_of.items() for m in mem}

    # ---- T2b: clause-initial cc with no conj (Sed, Nec, Et ...) -> COORD over the clause head
    if o.get("lone_cc", True):
        for w in rng:
            h = uh[w]
            if ur[w] == "cc" and h and h not in group_of and w < h and up[h] in ("VERB", "AUX") \
                    and base[h] in ("PRED", "ADV", "OBJ", "SBJ", "ATR", "PNOM"):
                ahead[w], arel[w] = ahead[h], "COORD"
                ahead[h] = w
                arel[h] = (base[h]) + "_CO"

    # ---- T3: function-word wrappers (AuxP / AuxC) take over their argument's slot
    top = list(range(n + 1))
    for w in rng:
        if ur[w] not in ("case", "mark"):
            continue
        h = uh[w]
        if h == 0:
            continue
        is_verb = up[h] in ("VERB", "AUX") or up[w] == "SCONJ"
        lab = "AuxC" if (ur[w] == "mark" and is_verb) else "AuxP"
        if ur[w] == "case" and up[w] == "SCONJ":
            lab = "AuxC"
        t = top[h]
        g = group_of.get(h)
        if o["lift"] and g is not None and members_of[g][0] == h and w < h:
            others = [m for m in members_of[g] if m != h]
            if not any(uh[k] == m and ur[k] == ur[w] for m in others for k in rng):
                t = coord_of[g]
                ahead[w] = ahead[t]
                ahead[t] = w
                arel[w] = lab
                continue
        ahead[w] = ahead[t]
        ahead[t] = w
        arel[w] = lab
        top[h] = w

    # ---- T4: punctuation
    last = n
    while last > 1 and form[last] in BRACKET:
        last -= 1
    for p in rng:
        if ur[p] != "punct" or arel[p] == "COORD":
            continue
        h = uh[p]
        if p == last and form[p] in FINAL_PUNCT:
            ahead[p], arel[p] = 0, "AuxK"
            continue
        arel[p] = "AuxG" if form[p] in BRACKET else "AuxX"
        if h == 0:
            ahead[p] = 0
            continue
        t = h
        g = group_of.get(h)
        if o["punct_top"] and arel[top[h]] == "AuxC":
            t = top[h]
        if o.get("punct_coord", True) and g is not None and p < h and (h != members_of[g][0] or o.get("punct_coord_first", True)):
            t = coord_of[g]
        ahead[p] = t

    for i in rng:
        if arel[i] == "":
            arel[i] = "COORD" if ur[i] == "cc" else "AuxY"
    xpos = [postag(up[i], ft[i], tok[i - 1]["deprel"]) for i in rng]
    return xpos, ahead[1:], arel[1:]


# ------------------------------------------------------------------- I/O

def convert_file(src, dst, opts=None):
    out, block = [], []

    def flush():
        if not block:
            return
        toks = []
        for l in block:
            if l.startswith("#"):
                continue
            r = l.split("\t")
            if r[0].isdigit():
                toks.append(dict(form=r[1], lemma=r[2], upos=r[3], feats=parse_feats(r[5]),
                                 head=int(r[6]) if r[6].isdigit() else 0, deprel=r[7]))
        xpos, head, rel = convert_sentence(toks, opts) if toks else ([], [], [])
        k = 0
        for l in block:
            if l.startswith("#"):
                out.append(l)
                continue
            f = l.split("\t")
            if f[0].isdigit():
                f[4], f[5], f[6], f[7] = xpos[k], ola_feats(xpos[k]), str(head[k]), rel[k]
                k += 1
            out.append("\t".join(f))
        out.append("")
        block.clear()

    with open(src, encoding="utf-8") as fh:
        for line in fh:
            line = line.rstrip("\n")
            if line == "":
                flush()
            else:
                block.append(line)
    flush()
    with open(dst, "w", encoding="utf-8") as fh:
        fh.write("\n".join(out) + ("\n" if out else ""))


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    convert_file(sys.argv[1], sys.argv[2])

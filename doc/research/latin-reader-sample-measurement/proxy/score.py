#!/usr/bin/env python3
"""Shared scorer for the #3867 proxy evaluation.

    score.py GOLD.conllu SYSTEM.conllu [--space agdt|ud] [--filter key=v1|v2 ...] [--per-token OUT.jsonl]
             [--top-mismatch N] [--min-sentences N]

GOLD and SYSTEM are CoNLL-U files aligned 1:1 (same sentence order, same tokens/ids/forms; forms are compared
after u/v-i/j-case folding and a mismatch is a hard error). Prints one JSON object on stdout.

Spaces
  agdt : gold is AGDT-native (XPOS = 9-position postag, DEPREL = AGDT relation with _CO/_AP suffixes). The system
         must also carry AGDT XPOS and AGDT DEPREL (run ud2agdt first for UD-shaped output). Postag positions are compared
         directly. LAS is exact on the full label and on the base label (suffix stripped).
  ud   : gold is UD-native (PROIEL). Morphology is compared in a common space of AGDT letters, derived from the gold
         UD FEATS on one side and from the system's XPOS (if AGDT-shaped) or its UD FEATS on the other (see FEATURE MAP).
         UAS/LAS are scored only if the system DEPREL is in UD space; an AGDT-relation system gets syntax=null.

Reported (each as {acc, n}; "all" = every token, "nopunct" = tokens whose GOLD pos is not punctuation)
  lemma_raw   exact string match
  lemma_norm  after mechanical normalisation (see NORMALISER): macrons, case, u/v, i/j, homograph digits, alternatives
  lemma_alias lemma_norm plus the small documented convention-alias table (se=sui, quis=qui, aliquis=aliqui)
  upos        gold UPOS vs system UPOS (only where both sides carry a real UPOS; AGDT-native gold has none -> null)
  pos_letter  coarse AGDT POS letter (gold XPOS[0] or UPOS-mapped; same for the system)
  pos_<name>, postag_full    AGDT postag positions 1-9 (person..degree) and the full 9-char tag;
                             "acc_applicable" restricts to tokens whose gold value is not '-' (the scorable ones)
  det_VerbForm/Mood/Case/Tense/Aspect/Gender/Number  the detector-relevant UD features, derived from the canonical
                             postag on both sides (deterministic function of positions; see FEATURE MAP)
  ud_*        native UD features, compared directly when both sides carry UD-named features
  uas, las, las_base (relation without _CO/_AP/UD subtype), co_flag (agdt only: _CO on gold vs system), las_co (LAS on
              tokens whose gold relation carries _CO), las_nonco; each with all/nopunct

NORMALISER (lemma_norm): NFKD, drop combining marks (macrons, breves); lowercase; j->i, v->u; strip homograph digits,
  '#', '^', '_' and surrounding whitespace; a system lemma holding alternatives separated by ',', '/', '|' or ' ' is correct
  if ANY alternative equals the gold lemma (counted in lemma_alt_hits). Nothing else is merged.
FEATURE MAP (UD <-> AGDT letters): Case Nom/Gen/Dat/Acc/Abl/Voc/Loc = n/g/d/a/b/v/l; Number Sing/Plur = s/p; Gender
  Masc/Fem/Neut = m/f/n (multi-valued UD gender such as 'Masc,Neut' is excluded from the gender metric); Mood
  Ind/Sub/Imp = i/s/m, VerbForm Inf/Part/Ger/Gdv/Sup = n/p/d/g/u in the mood slot; Tense+Aspect -> letter
  (Pres p; Past+Imp i; Past+Perf r; Pqp l; Fut+Perf t; Fut f; no Tense: Perf r, Imp p, Prosp f); Voice Act/Pass = a/p
  (AGDT deponent d/e is folded to p in the ud space because UD-PROIEL marks deponents Voice=Pass); Degree Cmp/Sup = c/s,
  Pos = '-'. Reverse mapping used for the detector features: Tense p Pres, i/r Past, l Pqp, t/f Fut; Aspect p/i/f Imp,
  r/l/t Perf.
"""
import argparse
import json
import re
import sys
import unicodedata
from collections import Counter

AGDT_TAG = re.compile(r"^[nvadcrpmieulgxt\-][123\-_][sp\-_][pirltf\-_][ismnpdgu\-_][apde\-_][mfn\-_][ngdabvl\-_][csp\-_]$")
AGDT_BASE = {"SBJ", "OBJ", "ATR", "ADV", "PRED", "PNOM", "OCOMP", "COORD", "APOS", "ExD", "AuxP", "AuxC", "AuxX", "AuxK",
             "AuxY", "AuxZ", "AuxV", "AuxG", "AuxR", "AtvV", "ATV", "AtvV", "PRED", "ExD0", "AuxS"}
CASE = {"Nom": "n", "Gen": "g", "Dat": "d", "Acc": "a", "Abl": "b", "Voc": "v", "Loc": "l"}
NUM = {"Sing": "s", "Plur": "p"}
GEN = {"Masc": "m", "Fem": "f", "Neut": "n"}
MOOD = {"Ind": "i", "Sub": "s", "Imp": "m"}
VFORM = {"Inf": "n", "Part": "p", "Ger": "d", "Gdv": "g", "Sup": "u"}
DEG = {"Cmp": "c", "Sup": "s", "Pos": "-"}
VOICE = {"Act": "a", "Pass": "p"}
U2L = {"NOUN": "n", "PROPN": "n", "VERB": "v", "AUX": "v", "ADJ": "a", "ADV": "d", "PRON": "p", "DET": "p", "ADP": "r",
       "CCONJ": "c", "SCONJ": "c", "NUM": "m", "INTJ": "i", "PUNCT": "u", "PART": "d", "X": "x", "SYM": "x"}
NAMES = ["pos", "person", "number", "tense", "mood", "voice", "gender", "case", "degree"]
ALIAS = {"se": "sui", "quis": "qui", "aliquis": "aliqui"}
# reverse (letters -> UD) used for derived detector features
R_CASE = {v: k for k, v in CASE.items()}
R_NUM = {v: k for k, v in NUM.items()}
R_GEN = {v: k for k, v in GEN.items()}
R_MOOD = {"i": "Ind", "s": "Sub", "m": "Imp"}
R_VF = {"i": "Fin", "s": "Fin", "m": "Fin", "n": "Inf", "p": "Part", "d": "Ger", "g": "Gdv", "u": "Sup"}
R_TENSE = {"p": "Pres", "i": "Past", "r": "Past", "l": "Pqp", "t": "Fut", "f": "Fut"}
R_ASP = {"p": "Imp", "i": "Imp", "f": "Imp", "r": "Perf", "l": "Perf", "t": "Perf"}
DET = ["VerbForm", "Mood", "Case", "Tense", "Aspect", "Gender", "Number"]


# ------------------------------------------------------------------ io
def read(path):
    sents, cur = [], None
    for l in open(path, encoding="utf8"):
        l = l.rstrip("\n")
        if not l:
            if cur and cur["toks"]:
                sents.append(cur)
            cur = None
            continue
        if cur is None:
            cur = {"meta": {}, "toks": []}
        if l.startswith("#"):
            m = re.match(r"# (\S+) = (.*)", l)
            if m:
                cur["meta"][m.group(1)] = m.group(2)
        else:
            t = l.split("\t")
            if t[0].isdigit():
                cur["toks"].append(t)
    if cur and cur["toks"]:
        sents.append(cur)
    return sents


def fold(x):
    return re.sub(r"[^a-z]", "", unicodedata.normalize("NFKD", x).lower().replace("j", "i").replace("v", "u"))


def feats(s):
    d = {}
    if s and s != "_":
        for kv in s.split("|"):
            if "=" in kv:
                k, v = kv.split("=", 1)
                d[k] = v
    return d


# ------------------------------------------------------------------ lemma
def norm_lemma(x):
    x = unicodedata.normalize("NFKD", x)
    x = "".join(c for c in x if not unicodedata.combining(c)).lower().replace("j", "i").replace("v", "u")
    return x


def lemma_forms(x):
    """-> list of alternatives, each normalised."""
    if not re.search(r"[^\W\d_]", x):  # punctuation / digits only: never split
        return [re.sub(r"(?<=\D)\d+$", "", x)]
    alts = [a for a in re.split(r"[,/| ]+", x) if a] or [x]
    out = []
    for a in alts:
        a = norm_lemma(a)
        a = re.sub(r"[#^_]", "", a)
        a = re.sub(r"\d+$", "", a)
        out.append(a.strip())
    return out


# ------------------------------------------------------------------ canonical token
def canon_from_agdt(tag):
    tag = tag.replace("_", "-")
    c = {n: tag[i] for i, n in enumerate(NAMES)}
    if c["degree"] == "p":  # AGDT explicit positive == UD Degree=Pos == unmarked
        c["degree"] = "-"
    return c


def canon_from_ud(upos, f):
    c = {n: "-" for n in NAMES}
    c["pos"] = U2L.get(upos, "x")
    c["person"] = f.get("Person", "-")[:1] if f.get("Person") in ("1", "2", "3") else "-"
    c["number"] = NUM.get(f.get("Number"), "-")
    g = f.get("Gender")
    c["gender"] = None if g and "," in g else GEN.get(g, "-")
    c["case"] = CASE.get(f.get("Case"), "-")
    vf, md = f.get("VerbForm"), f.get("Mood")
    c["mood"] = MOOD.get(md) or VFORM.get(vf) or "-"
    T, A = f.get("Tense"), f.get("Aspect")
    if T == "Pres":
        t = "p"
    elif T == "Past":
        t = "i" if A == "Imp" else "r"
    elif T == "Pqp":
        t = "l"
    elif T == "Fut":
        t = "t" if A == "Perf" else "f"
    elif A == "Perf":
        t = "r"
    elif A == "Imp":
        t = "p"
    elif A == "Prosp":
        t = "f"
    else:
        t = "-"
    c["tense"] = t
    c["voice"] = VOICE.get(f.get("Voice"), "-")
    c["degree"] = DEG.get(f.get("Degree"), "-")
    return c


AGDT_LETTER_VAL = {"Case": R_CASE, "Number": R_NUM, "Gender": R_GEN}


def feats_are_agdt_letters(f):
    return any(len(v) == 1 and v.islower() for k, v in f.items() if k in ("Case", "Number", "Gender", "Mood", "Tense", "Voice"))


def token_canon(row, space, side):
    """-> (canon dict | None, is_agdt_tag)"""
    xpos, upos, f = row[4], row[3], feats(row[5])
    if AGDT_TAG.match(xpos or ""):
        c = canon_from_agdt(xpos)
        if space == "ud" and c["voice"] in ("d", "e"):
            c["voice"] = "p"
        return c, True
    if upos not in ("_", ""):
        return canon_from_ud(upos, f), False
    return None, False


def det_features(c):
    if c is None:
        return {k: None for k in DET}
    m = c["mood"]
    return {"VerbForm": R_VF.get(m), "Mood": R_MOOD.get(m), "Case": R_CASE.get(c["case"]), "Tense": R_TENSE.get(c["tense"]),
            "Aspect": R_ASP.get(c["tense"]), "Gender": R_GEN.get(c["gender"]) if c["gender"] else None, "Number": R_NUM.get(c["number"])}


def split_rel(rel, space):
    if space == "agdt":
        m = re.match(r"^(.*?)((?:_[A-Z]{2})*)$", rel)
        return m.group(1), m.group(2)
    base = rel.split(":")[0]
    return base, rel[len(base):]


# ------------------------------------------------------------------ main
class Acc:
    def __init__(self):
        self.c = Counter()
        self.n = Counter()

    def add(self, key, ok, applicable=True):
        if ok is None:
            return
        self.n[key] += 1
        self.c[key] += 1 if ok else 0

    def out(self):
        return {k: {"acc": round(self.c[k] / self.n[k], 4) if self.n[k] else None, "n": self.n[k]} for k in sorted(self.n)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("gold")
    ap.add_argument("system")
    ap.add_argument("--space", choices=["agdt", "ud"], default="agdt")
    ap.add_argument("--filter", action="append", default=[], help="gold sentence comment key=v1|v2 (repeatable, AND)")
    ap.add_argument("--per-token", dest="per_token")
    ap.add_argument("--top-mismatch", type=int, default=0, help="include the N most frequent lemma_norm mismatch pairs")
    a = ap.parse_args()

    G, S = read(a.gold), read(a.system)
    if len(G) != len(S):
        sys.exit("sentence count differs: gold %d system %d" % (len(G), len(S)))
    flt = []
    for f in a.filter:
        k, v = f.split("=", 1)
        flt.append((k, set(v.split("|"))))

    notes = []
    accs = {"all": Acc(), "nopunct": Acc()}
    mism = Counter()
    alt_hits = 0
    syntax_ok = None
    gold_no_syntax = False
    pt = open(a.per_token, "w") if a.per_token else None
    nsent = 0
    ntok = Counter()
    for si, (g, s) in enumerate(zip(G, S)):
        if "sent_id" in g["meta"] and "sent_id" in s["meta"] and g["meta"]["sent_id"] != s["meta"]["sent_id"]:
            sys.exit("sent_id mismatch at sentence %d: %s vs %s" % (si, g["meta"]["sent_id"], s["meta"]["sent_id"]))
        if len(g["toks"]) != len(s["toks"]):
            sys.exit("token count differs in sentence %d (%s): gold %d system %d" % (si, g["meta"].get("sent_id"), len(g["toks"]), len(s["toks"])))
        if any(g["meta"].get(k) not in v for k, v in flt):
            continue
        nsent += 1
        for gt, st in zip(g["toks"], s["toks"]):
            if fold(gt[1]) != fold(st[1]):
                sys.exit("form mismatch sentence %d token %s: %r vs %r" % (si, gt[0], gt[1], st[1]))
            gc, g_ag = token_canon(gt, a.space, "gold")
            sc, s_ag = token_canon(st, a.space, "sys")
            if gc is None:
                sys.exit("gold token has no usable morphology: sentence %d token %s" % (si, gt[0]))
            if a.space == "agdt" and not g_ag:
                sys.exit("--space agdt needs AGDT-native gold (XPOS 9-position tag)")
            if a.space == "agdt" and not s_ag:
                sys.exit("--space agdt: system sentence %d token %s has no AGDT XPOS; convert first (ud2agdt)" % (si, st[0]))
            gpunct = gc["pos"] == "u"
            ng = {"all": True, "nopunct": not gpunct}
            rec = {"s": si, "sent_id": g["meta"].get("sent_id"), "id": int(gt[0]), "form": gt[1], "punct": gpunct}
            # lemma
            ga = lemma_forms(gt[2])[0]
            sa = lemma_forms(st[2])
            ok_raw = gt[2] == st[2]
            ok_norm = ga in sa
            if ok_norm and len(sa) > 1 and sa[0] != ga:
                alt_hits += 1
            ok_alias = ok_norm or ALIAS.get(ga, ga) in [ALIAS.get(x, x) for x in sa]
            if not ok_norm and a.top_mismatch:
                mism[(ga, sa[0])] += 1
            rec.update(lemma_gold=gt[2], lemma_sys=st[2], lemma_raw_ok=ok_raw, lemma_norm_ok=ok_norm, lemma_alias_ok=ok_alias)
            # upos
            up = None
            if gt[3] not in ("_", "") and st[3] not in ("_", ""):
                up = gt[3] == st[3]
                rec["upos_ok"] = up
            # pos letter etc
            res = {}
            res["pos_letter"] = (gc["pos"] == (sc["pos"] if sc else None))
            full = True
            pos_ok = {}
            for n in NAMES[1:]:
                gv = gc[n]
                sv = sc[n] if sc else None
                if gv is None:  # excluded (multi-valued gender)
                    pos_ok[n] = None
                    continue
                if n == "gender" and sc and sc[n] is None:
                    sv = None
                ok = gv == sv
                pos_ok[n] = ok
                if not ok:
                    full = False
            full = full and gc["pos"] == (sc["pos"] if sc else None) and all(v is not False for v in pos_ok.values())
            res["postag_full"] = full if all(v is not None for v in pos_ok.values()) else None
            gd, sd = det_features(gc), det_features(sc)
            for k in DET:
                if gd[k] is None and gc["gender"] is None and k == "Gender":
                    continue
                res["det_" + k] = gd[k] == sd[k]
            # native UD features
            gf, sf = feats(gt[5]), feats(st[5])
            if gf and sf and not feats_are_agdt_letters(gf) and not feats_are_agdt_letters(sf):
                for k in DET:
                    if k in gf or k in sf:
                        res["ud_" + k] = gf.get(k) == sf.get(k)
            # syntax
            sy = {}
            gh, sh = gt[6], st[6]
            gb, gs = split_rel(gt[7], a.space)
            sb, ss = split_rel(st[7], a.space)
            sys_is_agdt_rel = sb[:1].isupper()
            if gh == "_":  # gold carries no syntax (LASLA)
                syntax_ok = False if syntax_ok is None else syntax_ok
                gold_no_syntax = True
            elif a.space == "ud" and sys_is_agdt_rel:
                syntax_ok = False
            elif a.space == "agdt" and not sys_is_agdt_rel:
                # a UD-looking relation in agdt space: refuse silently-wrong numbers
                sys.exit("--space agdt: system relation %r (sentence %d token %s) is not an AGDT relation; convert first" % (st[7], si, st[0]))
            else:
                syntax_ok = True if syntax_ok is None else syntax_ok
                uas = gh == sh
                sy["uas"] = uas
                sy["las"] = uas and gt[7] == st[7]
                sy["las_base"] = uas and gb == sb
                if a.space == "agdt":
                    sy["co_flag"] = ("_CO" in gs) == ("_CO" in ss)
                    if "_CO" in gs:
                        sy["las_co"] = uas and gb == sb and "_CO" in ss
                    else:
                        sy["las_nonco"] = uas and gb == sb and "_CO" not in ss
                rec.update(head_ok=uas, deprel_ok=(gt[7] == st[7]), deprel_base_ok=(gb == sb), las_ok=sy["las"],
                           deprel_gold=gt[7], deprel_sys=st[7], head_gold=gh, head_sys=sh)
            rec["pos_letter_ok"] = res["pos_letter"]
            for n, v in pos_ok.items():
                rec["pos_" + n + "_ok"] = v
            rec["postag_ok"] = res["postag_full"]
            if pt:
                pt.write(json.dumps(rec, ensure_ascii=False) + "\n")
            for part, on in ng.items():
                if not on:
                    continue
                A = accs[part]
                ntok[part] += 1
                A.add("lemma_raw", ok_raw)
                A.add("lemma_norm", ok_norm)
                A.add("lemma_alias", ok_alias)
                A.add("upos", up)
                for k, v in res.items():
                    A.add(k, v)
                for n, v in pos_ok.items():
                    A.add("pos_" + n, v)
                    if v is not None and gc[n] != "-":
                        A.add("pos_" + n + "|applicable", v)
                for k, v in sy.items():
                    A.add(k, v)
    if pt:
        pt.close()
    if gold_no_syntax:
        notes.append("syntax null: gold has no HEAD/DEPREL (LASLA)")
    elif syntax_ok is False:
        notes.append("syntax null: system DEPREL is AGDT-shaped but gold is UD (no conversion applied)")
    out = {"gold": a.gold, "system": a.system, "space": a.space, "filter": a.filter, "sentences": nsent,
           "tokens": ntok["all"], "tokens_nopunct": ntok["nopunct"], "lemma_alt_hits": alt_hits,
           "syntax": bool(syntax_ok), "notes": notes}
    for part in ("all", "nopunct"):
        out[part] = accs[part].out()
    if a.top_mismatch:
        out["top_lemma_mismatch"] = [{"gold": g, "sys": s, "n": n} for (g, s), n in mism.most_common(a.top_mismatch)]
    json.dump(out, sys.stdout, indent=1, ensure_ascii=False)
    print()


if __name__ == "__main__":
    main()

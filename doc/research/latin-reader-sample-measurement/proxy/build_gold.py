#!/usr/bin/env python3
"""Build the held-out gold sets for the #3867 proxy evaluation (scratch only, never committed).

Inputs (all pinned, see README.md): src/UD_Latin-*, src/web/gi_{train,dev,test}.conllu (bowphs la_giuseppe),
src/LASLA/conllup. Output: ../gold/*.conllu + sets.json.

Selection is deterministic: sentences are taken whole, in (document, sentence number) order, by the rule stated for
each set. Every sentence gets `# mou_*` comment lines recording where each model lineage could have seen it, so the
scorer can subset (`--filter key=value`) to the held-out part for a given pipeline.
Run: python3 -I build_gold.py
"""
import glob
import json
import os
import re
from collections import defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
S = os.path.join(HERE, "src") + "/"
OUT = HERE + "/"
K = 30  # shingle length in letters (~5 words)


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
            cur = {"meta": [], "toks": []}
        if l.startswith("#"):
            cur["meta"].append(l)
        else:
            cur["toks"].append(l.split("\t"))
    if cur and cur["toks"]:
        sents.append(cur)
    return sents


def meta(s, k):
    for m in s["meta"]:
        mm = re.match(r"# %s = (.*)" % k, m)
        if mm:
            return mm.group(1)
    return None


def nz(x):
    return re.sub(r"[^a-z]", "", x.lower().replace("j", "i").replace("v", "u"))


def letters(forms):
    return "".join(nz(f) for f in forms)


def shingles(s):
    return {s[i:i + K] for i in range(len(s) - K + 1)}


def real_tokens(s):
    return [t for t in s["toks"] if t[0].isdigit()]  # drop empty nodes / multiword ranges


# ---------------------------------------------------------------- load
gi = {sp: read(S + "web/gi_%s.conllu" % sp) for sp in ("train", "dev", "test")}
udp = {sp: read(S + "UD_Latin-Perseus/la_perseus-ud-%s.conllu" % sp) for sp in ("train", "test")}
proiel = {sp: read(S + "UD_Latin-PROIEL/la_proiel-ud-%s.conllu" % sp) for sp in ("train", "dev", "test")}


def gi_key(s):
    d = meta(s, "doc_id").split(":")[-1]
    d = re.sub(r"(\.tb)?(\.xml)?$", "", d)
    d = re.sub(r"\.perseus-lat1$", "", d)
    return d + ".perseus-lat1", meta(s, "sent_id")


udp_key = {}
for sp, ss in udp.items():
    for s in ss:
        f, i = meta(s, "sent_id").split("@")
        udp_key[(f.split(".tb")[0].replace(".xml", "") , i)] = sp

# ---------------------------------------------------------------- gold set definitions
PROSE = {"phi0448.phi001": "Caesar BG", "phi0474.phi013": "Cicero Cat.", "phi0631.phi001": "Sallust",
         "phi1221.phi007": "Res Gestae", "phi1348.abo012": "Suetonius Aug.", "phi1351.phi005": "Tacitus Hist."}
sets = {}  # name -> list of (sentence, extra-meta dict)


def proiel_set(name, srcpat, splits):
    out = []
    for sp in splits:
        for s in proiel[sp]:
            if re.search(srcpat, meta(s, "source") or ""):
                out.append((s, {"mou_set": name, "mou_split": sp, "mou_native": "ud-proiel",
                                "mou_origin": "UD_Latin-PROIEL/" + sp, "mou_selfkey": "proiel:" + sp + ":" + meta(s, "sent_id")}))
    return out


sets["proiel_bg_test"] = proiel_set("proiel_bg_test", r"Gall\.", ["test"])
sets["proiel_bg_dev"] = proiel_set("proiel_bg_dev", r"Gall\.", ["dev"])
sets["proiel_att_test"] = proiel_set("proiel_att_test", r"Epistulae ad Atticum", ["test"])
sets["proiel_off_test"] = proiel_set("proiel_off_test", r"De officiis", ["test"])


def gi_item(name, s, sp):
    k = gi_key(s)
    return (s, {"mou_set": name, "mou_split": sp, "mou_native": "agdt", "mou_lp_split": sp,
                "mou_udp_split": udp_key.get(k, "none"), "mou_origin": "la_giuseppe/" + sp + "/" + k[0] + "@" + k[1],
                "mou_selfkey": "lp:" + sp + ":" + k[0] + "@" + k[1], "mou_doc": k[0].split(".perseus")[0]})


def docid(s):
    return gi_key(s)[0].replace(".perseus-lat1", "")


caes, prose = [], []
for sp in ("train", "dev", "test"):
    for s in gi[sp]:
        d = docid(s)
        if d == "phi0448.phi001":
            caes.append(gi_item("agdt_caesar", s, sp))
        if sp in ("dev", "test") and d in PROSE and udp_key.get(gi_key(s), "none") == "none":
            prose.append(gi_item("agdt_prose_heldout", s, sp))
order = lambda it: (it[1]["mou_doc"], int(meta(it[0], "sent_id")))
sets["agdt_caesar"] = sorted(caes, key=order)
sets["agdt_prose_heldout"] = sorted(prose, key=order)

# LASLA Caesar (lemma + UPOS + UD features only; no syntax). Deterministic sample: every 10th sentence (0-based index
# within each of the seven BG files), whole sentences.
lasla_items = []
for bk in range(1, 8):
    f = S + "LASLA/conllup/Caesar_BellumGallicum_CaesBG%d.conllup" % bk
    sents, cur = [], None
    for l in open(f, encoding="utf8"):
        l = l.rstrip("\n")
        if l.startswith("# sent_id"):
            cur = {"meta": [l], "toks": []}
            sents.append(cur)
        elif l.startswith("#") or not l:
            continue
        else:
            tt = l.split("\t")
            if tt[0].isdigit():
                cur["toks"].append(tt[:10])
    for i, s in enumerate(sents):
        if i % 10 == 0:
            sid = meta(s, "sent_id")
            for tt in s["toks"]:  # LASLA has no syntax: HEAD/DEPREL stay "_"; drop the LASLA-specific XPOS code? keep
                tt[6], tt[7], tt[8] = "_", "_", "_"
            lasla_items.append((s, {"mou_set": "lasla_bg_sample", "mou_split": "sample", "mou_native": "lasla",
                                    "mou_origin": "CIRCSE/LASLA/conllup/BG%d/%s" % (bk, sid), "mou_selfkey": "lasla:" + sid}))
sets["lasla_bg_sample"] = lasla_items

# ---------------------------------------------------------------- overlap flags (character shingles)
gold_sh = defaultdict(list)  # shingle -> [(set, index)]
for name, items in sets.items():
    for i, (s, ex) in enumerate(items):
        ex["_L"] = letters([t[1] for t in real_tokens(s)])
        for sh in shingles(ex["_L"]):
            gold_sh[sh].append((name, i))
flags = defaultdict(lambda: defaultdict(bool))  # (set,i) -> {flagname: True}


def scan(flagname, corpus, selfkey=None):
    """corpus: iterable of (key, letters)."""
    for key, L in corpus:
        hit = None
        for j in range(len(L) - K + 1):
            h = gold_sh.get(L[j:j + K])
            if h:
                for (name, i) in h:
                    if sets[name][i][1]["mou_selfkey"] == key:
                        continue
                    flags[(name, i)][flagname] = True


def sent_corpus(pref, sp, ss, keyf):
    for s in ss:
        yield pref + ":" + sp + ":" + keyf(s), letters([t[1] for t in real_tokens(s)])


scan("mou_ov_lp_train", sent_corpus("lp", "train", gi["train"], lambda s: "%s@%s" % gi_key(s)))
scan("mou_ov_udp_train", sent_corpus("udp", "train", udp["train"], lambda s: meta(s, "sent_id")))
for tb in ("PROIEL", "ITTB", "LLCT", "UDante", "CIRCSE"):
    for f in sorted(glob.glob(S + "UD_Latin-%s/*-ud-train.conllu" % tb)) + sorted(glob.glob(S + "UD_Latin-%s/*-ud-dev.conllu" % tb)):
        sp = "train" if "-train" in f else "dev"
        scan("mou_ov_ud_trdev", sent_corpus("proiel" if tb == "PROIEL" else tb, sp, read(f), lambda s: meta(s, "sent_id")))


def lasla_corpus():
    for f in sorted(glob.glob(S + "LASLA/conllup/*.conllup")):
        cur = []
        sid = None
        for l in open(f, encoding="utf8"):
            l = l.rstrip("\n")
            if l.startswith("# sent_id"):
                sid = l.split("=", 1)[1].strip()
            if l and not l.startswith("#"):
                t = l.split("\t")
                if t[0].isdigit():
                    cur.append(t[1])
            elif not l and cur:
                yield "lasla:" + sid, letters(cur)
                cur = []
        if cur:
            yield "lasla:" + str(sid), letters(cur)


scan("mou_ov_lasla", lasla_corpus())

# ---------------------------------------------------------------- write
summary = {}
for name, items in sets.items():
    lines, ntok, nsent = [], 0, 0
    nflag = defaultdict(int)
    for i, (s, ex) in enumerate(items):
        fl = flags[(name, i)]
        for fn in ("mou_ov_lp_train", "mou_ov_udp_train", "mou_ov_ud_trdev", "mou_ov_lasla"):
            ex[fn] = "1" if fl.get(fn) else "0"
            nflag[fn] += len(real_tokens(s)) if fl.get(fn) else 0
        # keep only original comments except obsolete mou lines; add ours
        for m in s["meta"]:
            lines.append(m)
        for k, v in ex.items():
            if k.startswith("_") or k == "mou_selfkey":
                continue
            lines.append("# %s = %s" % (k, v))
        toks = real_tokens(s)
        for t in toks:
            t = list(t)
            if ex["mou_native"] == "agdt":
                # la_giuseppe: UPOS column holds the AGDT POS letter, XPOS the 9-position postag. Keep XPOS; UPOS is not
                # available natively, so write "_" and let the scorer derive the coarse POS from XPOS.
                t[3] = "_"
            lines.append("\t".join(t))
        lines.append("")
        ntok += len(toks)
        nsent += 1
    open(OUT + name + ".conllu", "w", encoding="utf8").write("\n".join(lines) + "\n")
    punct = sum(1 for (s, ex) in items for t in real_tokens(s) if t[3] == "PUNCT" or t[4].startswith("u"))
    summary[name] = {"sentences": nsent, "tokens": ntok, "punct_tokens": punct,
                     "tokens_in_sentences_flagged": dict(nflag),
                     "by_split": {sp: sum(len(real_tokens(s)) for s, ex in items if ex["mou_split"] == sp)
                                  for sp in sorted({ex["mou_split"] for s, ex in items})}}
    if name == "agdt_prose_heldout":
        summary[name]["by_doc"] = {d: sum(len(real_tokens(s)) for s, ex in items if ex["mou_doc"] == d) for d in PROSE}
json.dump(summary, open(OUT + "sets.json", "w"), indent=1)
print(json.dumps(summary, indent=1))

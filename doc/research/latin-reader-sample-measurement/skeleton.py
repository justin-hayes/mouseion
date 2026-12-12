"""Canonical tokenisation of the sample (sections 69-73) -> sample.conllu skeleton + sample.json.

Tokens: words and punctuation; enclitic -que split from galeīsque (the only enclitic in the sample).
Sentences end at . ? ! ; the citation is the section number.
"""
import json
import re
import unicodedata

S = {s["section"]: s for s in json.load(open("sections.json"))}
ENCLITIC = {"galeīsque": ("galeīs", "que")}
STRIP = str.maketrans("āēīōūȳĀĒĪŌŪȲ", "aeiouyAEIOUY")

sents = []
for sec in range(69, 74):
    text = S[sec]["text"]
    toks = re.findall(r"[^\W\d_]+|[^\w\s]", text)
    cur = []
    for t in toks:
        if t in ENCLITIC:
            cur += list(ENCLITIC[t])
        else:
            cur.append(t)
        if t in ".?!":
            sents.append({"section": sec, "tokens": cur})
            cur = []
    assert not cur, (sec, cur)

out = []
with open("sample.conllu", "w") as f:
    per = {}
    for s in sents:
        per[s["section"]] = per.get(s["section"], 0) + 1
        sid = f"ff-{s['section']}-{per[s['section']]}"
        text = ""
        for i, t in enumerate(s["tokens"]):
            if i and not (re.fullmatch(r"[^\w\s(]", t) or s["tokens"][i - 1] == "(" or t == "que"):
                text += " "
            text += t
        f.write(f"# sent_id = {sid}\n# citation = {s['section']}\n# text = {text}\n")
        for i, t in enumerate(s["tokens"], 1):
            misc = "SpaceAfter=No" if i < len(s["tokens"]) and (
                re.fullmatch(r"[^\w\s(]", s["tokens"][i]) or t == "(" or s["tokens"][i] == "que") else "_"
            f.write(f"{i}\t{t}\t_\t_\t_\t_\t_\t_\t_\t{misc}\n")
        f.write("\n")
        out.append({"sent_id": sid, "section": s["section"], "text": text, "text_plain": text.translate(STRIP),
                    "tokens": s["tokens"]})
json.dump(out, open("sample.json", "w"), ensure_ascii=False, indent=1)
n = sum(len(s["tokens"]) for s in out)
w = sum(1 for s in out for t in s["tokens"] if re.match(r"\w", t))
print(len(out), "sentences,", n, "tokens,", w, "word tokens")

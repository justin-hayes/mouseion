"""Extract Fabulae Faciles sections from the pinned Gutenberg 8997-8.txt (throwaway).

Keeps lines 323-1883, drops English summaries (italic blocks _..._), story headings,
section title lines, [Illustration] lines. Maps acute vowels to macrons.
Writes sections.json: [{"section": n, "title": str, "text_acute": str, "text": str}]
"""
import json
import re
import sys
import unicodedata

ROMAN = {"II": 11}
ACUTE = str.maketrans("áéíóúýÁÉÍÓÚÝ", "āēīōūȳĀĒĪŌŪȲ")

raw = open(sys.argv[1], "rb").read().decode("latin-1").replace("\r\n", "\n")
lines = raw.split("\n")[322:1883]

title_re = re.compile(r"^(\d+|II)\. _(.+?)_\s*$")
sections = []
cur = None
in_italic = False
for ln in lines:
    s = ln.strip()
    if in_italic:
        if s.endswith("_") or s.endswith("_."):
            in_italic = False
        continue
    m = title_re.match(s)
    if m:
        n = ROMAN.get(m.group(1)) or int(m.group(1))
        cur = {"section": n, "title": m.group(2), "lines": []}
        sections.append(cur)
        continue
    if s.startswith("_"):
        if not (s.endswith("_") or s.endswith("_.")) or s == "_":
            in_italic = True
        continue
    if s.startswith("[Illustration"):
        continue
    if cur is None or not s:
        if cur is not None:
            cur["lines"].append("")
        continue
    if s.isupper():  # story headings like PERSEUS
        continue
    cur["lines"].append(s)

out = []
for sec in sections:
    paras = re.split(r"\n\s*\n", "\n".join(sec["lines"]).strip())
    text_acute = "\n\n".join(" ".join(p.split()) for p in paras if p.strip())
    text_acute = unicodedata.normalize("NFC", text_acute)
    out.append({
        "section": sec["section"],
        "title": sec["title"],
        "text_acute": text_acute,
        "text": text_acute.translate(ACUTE),
    })
json.dump(out, open(sys.argv[2], "w"), ensure_ascii=False, indent=1)
nums = [s["section"] for s in out]
print(len(out), "sections; missing:", sorted(set(range(1, 101)) - set(nums)), "dups:", len(nums) - len(set(nums)))
print("words:", sum(len(re.findall(r"[^\W\d_]+", s["text"])) for s in out))

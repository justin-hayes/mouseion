import json, collections
from mkens import *
W = os.path.expanduser("~/.cache/scratch/wf3857")
recs = [json.loads(l) for l in open(FILLED + "reader_sample.jsonl")]
blocks = read_blocks(W + "/route-a/out/latinpipe.conllu")
assert len(blocks) == 30
orig = [list(b) for b in blocks]
log = []
for r in recs:
    b = blocks[r["s"]]
    idx = {int(l.split("\t")[0]): i for i, l in enumerate(b) if l and l[0].isdigit()}
    for x in r["flagged"]:
        d = x.get("decision")
        if not d: continue
        i = idx[x["id"]]; c = b[i].split("\t"); pc = False
        for fld, col in (("lemma", 2), ("postag", 4), ("head", 6), ("rel", 7)):
            v = d.get(fld)
            if v is None or str(v) == c[col]: continue
            log.append((r["s"], x["id"], fld, d.get("source"), d.get("conf")))
            if fld == "postag": pc = True
            c[col] = str(v)
        if pc:
            c[3] = UPOS.get(c[4][0], "X"); c[5] = feats_from(c[4])
        b[i] = "\t".join(c)
open(A + "/reader_ensemble.conllu", "w", encoding="utf8").write("\n\n".join("\n".join(b) for b in blocks) + "\n\n")
# stats
words = punct = 0; chg = collections.Counter(); tok = set()
for r in recs:
    for v in r["forms"]: pass
nw = 0
for si, b in enumerate(blocks):
    for l0, l1 in zip(orig[si], b):
        if l0 and l0[0].isdigit():
            a, c = l0.split("\t"), l1.split("\t")
            isp = a[4].startswith("u") and not any(ch.isalnum() for ch in a[1])
            if not isp: nw += 1
            ch = [n for n, k in (("lemma", 2), ("postag", 4), ("head", 6), ("rel", 7)) if a[k] != c[k]]
            if a[4][0] != c[4][0]: ch.append("pos_letter")
            if ch: tok.add((si, a[0]))
            for n in ch: chg[n] += 1
st = {"tokens": 733, "word_tokens": nw, "changed_fields": dict(chg), "tokens_changed_any": len(tok), "decision_changes_by_source": dict(collections.Counter(s for _, _, f, s, _ in log)), "n_changes": len(log)}
# same stats on the two proxy sets (LP-held-out tokens)
ch = json.load(open(A + "/ens/changes.json"))
for name, ntok in (("agdt_prose_heldout", 2383), ("proiel_att_test", 3116)):
    c = collections.Counter(f for _, _, f, *_ in ch[name]); st[name] = {"decision_changes": dict(c), "n_tok_ref": ntok}
json.dump(st, open("reader_ens.json", "w"), indent=1); print(json.dumps(st))

"""Apply adjudication decisions to LatinPipe output; build ensemble + combo A conllu files and per-token scores."""
import json, subprocess, sys
from lib import *
FILLED = A + "/adjudicate/filled/"
UPOS = {'n':'NOUN','v':'VERB','t':'VERB','a':'ADJ','d':'ADV','p':'PRON','r':'ADP','c':'CCONJ','m':'NUM','i':'INTJ','e':'INTJ','u':'PUNCT','l':'DET','g':'PART','x':'X'}
ORDER = ['Person','Number','Tense','Mood','Voice','Gender','Case','Degree']
def feats_from(tag):
    f = [k + "=" + v for k, v in zip(ORDER, tag[1:]) if v not in "-_"]
    return "|".join(f) if f else "_"
def read_blocks(path):
    return [b.split("\n") for b in open(path, encoding="utf8").read().strip("\n").split("\n\n")]
def write(path, blocks):
    open(path, "w", encoding="utf8").write("\n\n".join("\n".join(b) for b in blocks) + "\n\n")
def apply(blocks, recs, rederive=False):
    """returns new blocks and change log"""
    log = []
    for r in recs:
        b = blocks[r["s"]]
        idx = {int(l.split("\t")[0]): i for i, l in enumerate(b) if l and l[0].isdigit()}
        for x in r["flagged"]:
            d = x.get("decision")
            if not d: continue
            i = idx[x["id"]]; c = b[i].split("\t")
            for fld, col in (("lemma", 2), ("postag", 4), ("head", 6), ("rel", 7)):
                v = d.get(fld)
                if v is None: continue
                v = str(v)
                if c[col] != v:
                    log.append((r["s"], x["id"], fld, c[col], v, d.get("source"), d.get("conf")))
                    c[col] = v
            if rederive and AG_OK(c[4]):
                c[3] = UPOS.get(c[4][0], "X"); c[5] = feats_from(c[4])
            b[i] = "\t".join(c)
    return blocks, log
AG_OK = lambda t: bool(sc.AGDT_TAG.match(t))
if __name__ == "__main__":
    allog = {}
    for name in ("agdt_prose_heldout", "proiel_att_test"):
        recs = [json.loads(l) for l in open(FILLED + name + ".jsonl")]
        blocks = read_blocks(R + "/latinpipe/%s.conllu" % name)
        blocks, log = apply(blocks, recs)
        write(A + "/ens/%s.ens.conllu" % name, blocks); allog[name] = log
        # combo A: LP + LatinCy lemma on every token
        lc = sc.read((R + "/latincy_trf/%s.agdt.conllu" if name.startswith("agdt") else R + "/latincy_trf/%s.ud.conllu") % name)
        blocks = read_blocks(R + "/latinpipe/%s.conllu" % name)
        for si, b in enumerate(blocks):
            k = 0
            for i, l in enumerate(b):
                if l and l[0].isdigit():
                    c = l.split("\t"); c[2] = lc[si]["toks"][k][2]; b[i] = "\t".join(c); k += 1
        write(A + "/ens/%s.A.conllu" % name, blocks)
        space = SPACE[name]
        for tag in ("ens", "A"):
            subprocess.run("python3 -I %s/score.py --space %s --per-token %s/pt/%s_%s.jsonl %s/gold/%s.conllu %s/ens/%s.%s.conllu > %s/ens/%s.%s.score.json" % (P, space, A, tag, name, P, name, A, name, tag, A, name, tag), shell=True, check=True)
    json.dump(allog, open(A + "/ens/changes.json", "w"))
    print({k: len(v) for k, v in allog.items()})

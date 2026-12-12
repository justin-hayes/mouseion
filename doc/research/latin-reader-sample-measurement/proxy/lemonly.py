import json
from lib import *
out = {}
for name in ("agdt_prose_heldout", "proiel_att_test"):
    S = Set(name)
    for p in ("ens", "A"):
        pt = [json.loads(l) for l in open("%s/pt/%s_%s.jsonl" % (A, p, name))]
        for t in S.toks: t[p] = {"r": pt[t["i"]]}
    sel = [t for t in S.toks if t["ho"]["lp"] and t["ho"]["latincy"]]
    o = {}
    for ref in ("lp", "A"):
        o["lemma-only vs " + ref] = boot_diff([(t["s"], t["ens"]["r"]["lemma_norm_ok"], t[ref]["r"]["lemma_norm_ok"]) for t in sel])
    out[name] = o
    print(name, {k: (round(100 * v["a"], 1), round(100 * v["diff"], 1), round(100 * v["lo"], 1), round(100 * v["hi"], 1)) for k, v in o.items()})
json.dump(out, open("lemonly.json", "w"))

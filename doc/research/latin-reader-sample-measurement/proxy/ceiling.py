"""Item 2a: converter ceiling on la_giuseppe sentences that exist in UD-Perseus (same texts as agdt_prose_heldout), by document."""
import re, json, subprocess, sys, os
from lib import *
S = P + "/gold/src/"
gi = {sp: sc.read(S + "web/gi_%s.conllu" % sp) for sp in ("train", "dev", "test")}
udp = {sp: sc.read(S + "UD_Latin-Perseus/la_perseus-ud-%s.conllu" % sp) for sp in ("train", "test")}
def key_gi(m):
    d = m["doc_id"].split(":")[-1]; d = re.sub(r"(\.tb)?(\.xml)?$", "", d); d = re.sub(r"\.perseus-lat1$", "", d)
    return d, m["sent_id"]
U = {}
for sp, ss in udp.items():
    for s in ss:
        f, i = s["meta"]["sent_id"].split("@")
        U[(f.split(".tb")[0].replace(".xml", "").replace(".perseus-lat1", ""), i)] = (sp, s)
print("udp sentences", len(U))
def rows(sent, kind):
    return sent["toks"]
gold_out, ud_out, info = [], [], []
nm = 0; ntot = 0
for sp, ss in gi.items():
    for s in ss:
        k = key_gi(s["meta"])
        ntot += 1
        if k not in U: continue
        usp, u = U[k]
        gt = [t for t in s["toks"]]; ut = [t for t in u["toks"]]
        if len(gt) != len(ut) or any(sc.fold(a[1]) != sc.fold(b[1]) for a, b in zip(gt, ut)):
            nm += 1; continue
        sid = "%s@%s" % k
        gold_out.append("# sent_id = %s\n# doc = %s\n# gi_split = %s\n# udp_split = %s\n" % (sid, k[0], sp, usp) + "\n".join("\t".join(t) for t in gt) + "\n")
        ud_out.append("# sent_id = %s\n" % sid + "\n".join("\t".join(t) for t in ut) + "\n")
        info.append((k[0], sp, usp, len(gt)))
open("ceil/gold.conllu", "w").write("\n".join(gold_out))
open("ceil/ud.conllu", "w").write("\n".join(ud_out))
print("gi sentences", ntot, "matched+aligned", len(info), "token-mismatch", nm, "tokens", sum(i[3] for i in info))
json.dump(info, open("ceil/info.json", "w"))

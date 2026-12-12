"""Re-attach AuxK to the clause root (la_giuseppe/LatinPipe convention) instead of 0 (AGDT XML / ud2agdt convention). usage: in out"""
import sys
def fix(path_in, path_out):
    out = []; sent = []
    def flush():
        if not sent: return
        rows = [r.split("\t") for r in sent if r and r[0].isdigit()]
        roots = [r for r in rows if r[6] == "0" and not r[7].startswith("AuxK")]
        if roots:
            rid = roots[0][0]
            for r in rows:
                if r[7].startswith("AuxK") and r[6] == "0": r[6] = rid
        k = 0; res = []
        for r in sent:
            if r and r[0].isdigit(): res.append("\t".join(rows[k])); k += 1
            else: res.append(r)
        out.extend(res)
    for l in open(path_in, encoding="utf8").read().split("\n"):
        if l == "":
            flush(); sent = []; out.append("")
        else: sent.append(l)
    flush()
    open(path_out, "w", encoding="utf8").write("\n".join(out).rstrip("\n") + "\n")
if __name__ == "__main__": fix(sys.argv[1], sys.argv[2])

# PROTOTYPE, throwaway (#4371). Three layouts of one agent-comparison report, switched by ?variant=A|B|C.
from runs import *
B=[s for s in A if not s['adr'] and not s['standalone']]
RV=lambda s:s['rev']['model'] if s['rev'] else 'ungraded'
def row(v):
    r=[s for s in v if s['rev']];h=[s for s in r if s['rev']['hard'] is not None]
    k=sum(s['accepted'] for s in v);hh=sum(s['rev']['hard'] for s in h)
    solo=[s for s in v if s['nusers']==1] or v
    return dict(n=len(v),acc=[k,len(v),*wilson(k,len(v))],hard=[hh,len(h),*wilson(hh,len(h))],unread=len(r)-len(h),
      wall=[q([s['wall'] for s in solo],.5),q([s['wall'] for s in solo],.9)],ptok=q([s['prompt_tok'] for s in v],.5)/1e6,out=q([s['tokens']['output'] for s in v],.5)/1e3,
      first=min(s['day'] for s in v),last=max(s['day'] for s in v))
g=C.defaultdict(list)
for s in B: g[(s['model'],RV(s))].append(s)
impl=[dict(model=k[0],reviewer=k[1],**row(v)) for k,v in sorted(g.items(),key=lambda x:-len(x[1]))]
mg=C.defaultdict(list)
for s in S:
    if s['agent']=='merger' and s['ticket'] and not re.search('CI|main|fix',s['title'] or ''): mg[s['model']].append(s)
merg=[dict(model=k,n=len(v),wall=[q([s['wall'] for s in v],.5),q([s['wall'] for s in v],.9)],ptok=q([s['prompt_tok'] for s in v],.5)/1e6,first=min(s['day'] for s in v),last=max(s['day'] for s in v)) for k,v in mg.items()]
rv=[]
for m in('sonnet/high','glm-5.3-flash/high'):
    v=[s for s in B if s['model'].startswith('deep') and RV(s)==m];x=[s['rev'] for s in v]
    rv.append(dict(model=m,wall=q([r['wall'] for r in x],.5),ptok=q([r['prompt_tok'] for r in x],.5)/1e6,**{k:row(v)[k] for k in('n','hard','unread','first','last')}))
lanes=C.defaultdict(C.Counter)
for s in S:
    if s['day']>='2026-11-23': lanes[s['agent']][(s['day'],s['model'])]+=1
lanes={a:[[d,m,n] for (d,m),n in sorted(c.items())] for a,c in lanes.items()}
days=C.defaultdict(list)
for s in B: days[s['day']].append(s)
daily=[dict(day=d,**row(v)) for d,v in sorted(days.items())]
exc=[dict(ticket=s['ticket'],title=G[s['ticket']]['title'],model=s['model'],reviewer=RV(s),day=s['day'],why='retried' if s['retried'] else 'repaired',
   what='; '.join(r['title'] for r in s['repairs']) or 'new attempt started') for s in B if s['attempt_no']==1 and not s['accepted']]
sent=sum(1 for s in sb0) if 'sb0' in globals() else sum(s['nusers']>1 and any(re.search(r'finding|fix (these|them|all)|fails|failed',u[1][:400],re.I) for u in s['users'][1:]) for s in B)
fin={}
gg=C.defaultdict(list)
for sp,r in R.items():
    m=C.Counter(s['rev']['model'].split('/')[0] for s in r['att'] if s['rev'])
    if m: gg[m.most_common(1)[0][0]].append(r)
for k in('sonnet','glm-5.3-flash'): fin[k]=summary([r for r in gg[k] if min(s['day'] for s in r['att'])>='2026-12-12'])
data=dict(impl=impl,merg=merg,rev=rv,lanes=lanes,daily=daily,exc=exc,sent=sent,fin=fin,total=len(B))
open('report.html','w').write(open('template.html').read().replace('__DATA__',json.dumps(data).replace('</','<\\/')))
print(json.dumps({k:data[k] for k in('merg','rev','sent','fin','total')},indent=0)[:2500],len(exc))

from stats import *
R=C.defaultdict(lambda:dict(att=[],fin=[],rr=[],std=[]))
for s in A:
    if not s['standalone'] and not s['adr']: R[G[s['ticket']]['parent']['number']]['att'].append(s)
roots=C.defaultdict(C.Counter)
for sp,r in R.items():
    for s in r['att']: roots[s['root']][sp]+=1
rs={k:v.most_common(1)[0][0] for k,v in roots.items()}
for s in S:
    sp=rs.get(s['root'])
    if not sp: continue
    if s['agent']=='reviewer' and s['parent_agent']!='implementer' and not re.search('convention|ticket|brief|#?%s\\b'%'x',s['title'] or '',re.I): R[sp]['fin'].append(s)
    if s['kind']=='run repair' and s['parent_id']==s['root']: R[sp]['rr'].append(s)
def summary(rows):
    n=len(rows);f=[sorted(r['fin'],key=lambda s:s['time_created'])[-1] if 0 else sorted(r['fin'],key=lambda s:s['time_created'])[0] for r in rows if r['fin']]
    c=[x for x in f if x['hard'] is not None];t=sum(len(r['att']) for r in rows)
    return dict(specs=n,tickets=t,final=len(f),classified=len(c),hard=sum(x['hard'] for x in c),finmodels=dict(C.Counter(x['model'] for x in f)),runrepairs=sum(len(r['rr']) for r in rows))
if __name__=='__main__':
    g=C.defaultdict(list)
    for sp,r in R.items():
        m=C.Counter(s['rev']['model'].split('/')[0] for s in r['att'] if s['rev'])
        g[m.most_common(1)[0][0] if m else 'none'].append(r)
    for k,v in g.items(): print(k,summary(v))
    # sonnet-reviewed specs limited to Dec 12+
    print('sonnet, Dec 12+',summary([r for r in g['sonnet'] if min(s['day'] for s in r['att'])>='2026-12-12']))
    print('deepseek impl, first review by', C.Counter(s['rev']['model'] for s in A if s['rev'] and s['model'].startswith('deep')))
    sb=[s for s in A if s['nusers']>1 and any(re.search(r'finding|fix (these|them|all)|fails|failed',u[1][:400],re.I) for u in s['users'][1:])]
    print('sent back in-session',C.Counter(s['model'] for s in sb))
    d=[s for s in A if s['model'].startswith('deep')]
    for m in('sonnet/high','glm-5.3-flash/high'):
        x=[s['rev'] for s in d if s['rev'] and s['rev']['model']==m]
        print(m,'rev wall med',round(q([r['wall'] for r in x],.5),1),'ptok %.2fM'%(q([r['prompt_tok'] for r in x],.5)/1e6),'nrev>1',sum(s['nrev']>1 for s in d if s['rev'] and s['rev']['model']==m))

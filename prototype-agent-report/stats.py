from build import *
import math
HARD=re.compile(r'hard[ -](?:spec[ -])?(?:violation|finding)|\*\*hard\b|\bblocking\b|high[- ]severity|\(hard\)',re.I)
NEG=re.compile(r"(\b(no|nothing|not|none|neither|zero|0|without|non|nor|never|keine?[nr]?|nichts|rather than|close to an?|leaning|called|than a|short of)\b|n't)[^.\n]{0,40}$|non-$",re.I)
def hard(t):
    if not t: return None
    hit=neg=False
    for m in HARD.finditer(t):
        if NEG.search(t[max(0,m.start()-45):m.start()]) or re.match(r'[^\n.]{0,12}:?\**\s*(none|no\b|0\b)',t[m.end():],re.I): neg=True
        else: hit=True
    if hit: return True
    if neg or re.search(r'(keine?n?|nichts)\b[^.\n]{0,40}(verst|befund|blockier|verletz)|keinen verst|no (concrete |spec )*(gaps?|deviations|mismatch|issues|findings|violations|problems|spec violations)|satisf|meets the|matches the|matches ticket|nothing in #|clean\.|does what',t,re.I): return False
    return None
def wilson(k,n,z=1.96):
    if not n: return (0,1)
    p=k/n;d=1+z*z/n;c=(p+z*z/2/n)/d;h=z*math.sqrt(p*(1-p)/n+z*z/4/n/n)/d
    return (max(0,c-h),min(1,c+h))
q=lambda v,p:sorted(v)[min(len(v)-1,int(p*len(v)))] if v else 0
import os
NOT=set(json.load(open('notHard.json'))) if os.path.exists('notHard.json') else set()
byparent=C.defaultdict(list)
for s in S:
    if s['agent']=='reviewer': s['hard']=False if s['id'] in NOT else hard(s['final']); byparent[s['parent_id']].append(s)
T=C.defaultdict(list)
for s in sorted(S,key=lambda s:s['time_created']):
    if s['kind'] in('attempt','repair') and s['ticket']: T[s['ticket']].append(s)
A=[]
for t,v in T.items():
    att=[s for s in v if s['kind']=='attempt']
    for i,s in enumerate(att):
        nxt=att[i+1]['time_created'] if i+1<len(att) else 9e15
        s['repairs']=[r for r in v if r['kind']=='repair' and s['time_created']<r['time_created']<nxt]
        s['attempt_no']=i+1;s['retried']=i+1<len(att)
        s['accepted']=i==0 and not s['repairs'] and not s['retried']
        rv=sorted(byparent[s['id']],key=lambda r:r['time_created'])
        s['rev']=rv[0] if rv else None;s['nrev']=len(rv)
        s['adr']='adr' in (G[t]['title'] or '').lower()[:14]
        s['standalone']=not G[t]['parent'];A.append(s)
if __name__=='__main__':
    print('attempts',len(A))
    def tab(key,rows):
        g=C.defaultdict(list)
        for s in rows: g[key(s)].append(s)
        for k,v in sorted(g.items(),key=lambda x:-len(x[1])):
            a=sum(s['accepted'] for s in v);r=[s for s in v if s['rev']];h=[s for s in r if s['rev']['hard'] is not None];hh=sum(s['rev']['hard'] for s in h)
            lo,hi=wilson(a,len(v));l2,h2=wilson(hh,len(h))
            print(k,'n',len(v),'acc %.0f%% [%.0f-%.0f]'%(100*a/len(v),100*lo,100*hi),'| rev',len(r),'classified',len(h),'hard %.0f%% [%.0f-%.0f]'%(100*hh/max(1,len(h)),100*l2,100*h2),'| wall med',round(q([s['wall'] for s in v],.5)),'p90',round(q([s['wall'] for s in v],.9)),'ptok med %.1fM'%(q([s['prompt_tok'] for s in v],.5)/1e6),'out %dk'%(q([s['tokens']['output'] for s in v],.5)/1e3),'retry#',sum(s['attempt_no']>1 for s in v))
    print('ALL');tab(lambda s:s['model'],A)
    B=[s for s in A if not s['adr'] and not s['standalone']]
    print('noADR spec-run');tab(lambda s:s['model'],B)
    print('by week');tab(lambda s:(s['model'],D.date.fromisoformat(s['day']).isocalendar()[1]),B)
    print('Dec1-6');tab(lambda s:s['model'],[s for s in B if '2026-12-01'<=s['day']<='2026-12-06'])
    print('by reviewer');tab(lambda s:(s['model'],s['rev']['model'] if s['rev'] else 'ungraded'),B)
    print('MERGER')
    g=C.defaultdict(list)
    for s in S:
        if s['agent']=='merger': g[(s['model'],'ticket' if s['ticket'] and not re.search('CI|main|fix',s['title'] or '') else 'other')].append(s)
    for k,v in sorted(g.items()):
        f=[s['final'][:500] for s in v]
        print(k,len(v),'wall',round(q([s['wall'] for s in v],.5),1),round(q([s['wall'] for s in v],.9)),'ptok %.2fM'%(q([s['prompt_tok'] for s in v],.5)/1e6),'stopped-ish',sum(bool(re.search(r'abort|not merged|nothing pushed|did not merge|stopped|blocked|not pushed',x,re.I)) for x in f))
    import random;random.seed(9)
    R=[s for s in S if s['agent']=='reviewer' and s['final']]
    print('classified',C.Counter(s['hard'] for s in R))
    json.dump([(s['title'],s['hard'],s['final'][:900]) for s in random.sample(R,30)],open('hardcheck.json','w'))

import json,re,collections as C,statistics as st,datetime as D
S=[json.loads(l) for l in open("sessions.jsonl")]
G={}
for l in open("issues.jsonl"):
    r=json.loads(l);G[r['number']]=r
MODEL=lambda s:"/".join(x for x in(s['models'][0][1],s['models'][0][2]) if x and x!='default') if s['models'] else '?'
def isleaf(n): return n in G and not (G[n]['subIssues']['totalCount'])
P=[r'(?:implement\w*|implementer for|deliver|fix(?:es|ing)?|review(?:ing)?(?: of)?|for|on|Ticket:)\s+(?:the\s+)?(?:GitHub\s+)?(?:ticket|issue)[:\s]+\**(?:https://github\.com/)?(?:justin-hayes/mouseion)?(?:/issues/)?#?(\d{3,4})',
   r'\b(?:ticket|Ticket:)\s*\**(?:https://github\.com/)?(?:justin-hayes/mouseion)?(?:/issues/)?\s*#?(\d{3,4})']
def ticket(s):
    t=s['users'][0][1].replace("You are a subagent spawned by another session.","") if s['users'] else ''
    for p in P:
        for m in re.finditer(p,t[:700],re.I):
            n=int(m[1])
            if isleaf(n): return n
    for m in re.finditer(r'\b(\d{3,4})\b',s['title'] or ''):
        n=int(m[1])
        if isleaf(n): return n
RUN=re.compile(r'final[- ]review|final fix|coverage|sonar|browser smoke|merge main|sync|conflict|CI fail|failing CI|rebase|batch \d|preflight|measure|baseline|flak|fix round',re.I)
REP=re.compile(r'^(fix|address|apply|finish|continue|complete|resume|close|tighten|repair|correct)|review (fix|finding)|follow-?up|findings',re.I)
IMPL=re.compile(r'\b(implement|you are the implementer|ticket:)',re.I)
def kind(s):
    if s['agent']!='implementer': return None
    ti=s['title'] or '';t=s['users'][0][1].replace("You are a subagent spawned by another session.","").strip() if s['users'] else ''
    if s['ticket'] is None: return 'run repair' if RUN.search(ti+' '+t[:300]) else 'other'
    if re.search(r'final|spec \d|PR \d',ti,re.I) and REP.search(ti): return 'run repair'
    m=re.search(r'(\d{4})',ti)
    if m and int(m[1]) in G and G[int(m[1])]['subIssues']['totalCount'] and REP.search(ti): return 'run repair'
    if REP.search(ti) or re.match(r'(fix|address|apply|finish|continue|complete|resume)',t,re.I): return 'repair'
    if RUN.search(ti): return 'run repair'
    return 'attempt'
for s in S:
    s['model']=MODEL(s);s['ticket']=ticket(s) if s['agent'] in('implementer','reviewer','merger') else None
    s['kind']=kind(s);s['prompt_tok']=s['tokens']['input']+s['tokens']['read']+s['tokens']['write'];s['day']=D.datetime.fromtimestamp(s['time_created']/1e3).strftime('%Y-%m-%d')
    s['wall']=(s['end']-s['time_created'])/60e3

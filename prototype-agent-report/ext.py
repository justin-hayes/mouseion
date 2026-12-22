import sqlite3,os,json,re
c=sqlite3.connect("file:"+os.path.expanduser("~/.local/share/opencode/opencode.db")+"?mode=ro",uri=True)
cols="id,parent_id,title,directory,agent,project_id,time_created,version,summary_additions,summary_deletions,idle_outcome".split(",")
S={r[0]:dict(zip(cols,r)) for r in c.execute("select %s from session_v2"%",".join(cols))}
roles={'implementer','reviewer','standards-reviewer','merger','scout','orchestrator'}
out=open("sessions.jsonl","w")
for s in S.values():
    if s['agent'] not in roles: continue
    ms=c.execute("select id,type,time_created,data from session_message where session_id=? order by seq",(s['id'],)).fetchall()
    tk=dict(input=0,output=0,reasoning=0,read=0,write=0);models=[];users=[];turns=0;active=0;last=None;texts=[];finals=[]
    end=s['time_created']; errs=0
    for mid,t,tc,d in ms:
        d=json.loads(d)
        end=max(end,tc)
        if t=='user': users.append((tc,d.get('text') or json.dumps(d)[:6000]))
        if t=='assistant':
            turns+=1;m=d.get('model') or {}
            k=(m.get('providerID'),m.get('id'),m.get('variant'))
            if k not in models: models.append(k)
            u=d.get('tokens') or {}
            for a in('input','output','reasoning'): tk[a]+=u.get(a) or 0
            ca=u.get('cache') or {}
            tk['read']+=ca.get('read') or 0;tk['write']+=ca.get('write') or 0
            tt=d.get('time') or {}
            if tt.get('completed'): end=max(end,tt['completed']); active+=min(tt['completed']-tt.get('created',tc),30*60e3)
            if d.get('error'): errs+=1
            tx="\n".join(p.get('text','') for p in (d.get('content') or []) if p.get('type')=='text')
            if not tx:
                tx="\n".join((json.loads(x[0]).get('text') or '') for x in c.execute("select data from session_part where message_id=? and type='text' order by ordinal",(mid,)))
            if tx.strip(): texts.append((tc,tx))
    s.update(models=models,tokens=tk,turns=turns,active_ms=active,end=end,users=users[:6],nusers=len(users),errors=errs,final=texts[-1][1] if texts else '',root=None)
    p=s; 
    while p.get('parent_id') and p['parent_id'] in S: p=S[p['parent_id']]
    s['root']=p['id'];s['root_agent']=p['agent'];s['parent_agent']=S.get(s['parent_id'],{}).get('agent')
    out.write(json.dumps(s)+"\n")

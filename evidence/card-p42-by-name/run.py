# run.py MODEL_URL KEY_FILE|- REPS OUT [FIRST_REP]. Beside it: ob, the built program, and lists/{files,github,browser}.json, the servers' tools/list.
import json,os,subprocess,sys,time,urllib.request
D=os.path.join(os.path.dirname(os.path.abspath(__file__)),''); sys.path.insert(0,D)
from tasks import T
from servers import FS,bad
base,key,reps,out=sys.argv[1:5]; first=int(sys.argv[5]) if len(sys.argv)>5 else 0; P=18742
SIZE=str(len(FS['/srv/docs/data/report.csv'])); L={n:{t['name']:t for t in json.load(open(D+'lists/'+n+'.json'))} for n in('files','github','browser')}
srv=subprocess.Popen(['python3','-I',D+'servers.py',str(P),D+'lists'],env={'PATH':'/usr/bin:/bin'})
def web(p,d=None): return json.loads(urllib.request.urlopen(urllib.request.Request('http://127.0.0.1:%d%s'%(P,p),data=d),timeout=10).read())
open(D+'ob.sh','w').write('#!/bin/bash\n'+('' if key=='-' else 'GW_KEY=$(<%s); export GW_KEY\n'%key)+'exec %sob "$@"\n'%D); os.chmod(D+'ob.sh',0o700)
arms={'whole':'false','name':'true'}; env={}
for n,v in arms.items():
    h=D+'home-'+n; os.makedirs(h+'/ob',exist_ok=True); os.makedirs(D+'proj',exist_ok=True)
    g={"title":"Gateway","api":"openai" if key=='-' else "anthropic","baseUrl":base,"discoverModels":False,"models":["gpt-6-luna"],"model":"gpt-6-luna"}
    g.update({"auth":"none"} if key=='-' else {"apiKeyEnv":["GW_KEY"]})
    json.dump({"provider":"gw","providers":{"gw":g},"autoMemoryEnabled":False,"mcpServers":{s:{"type":"http","url":"http://127.0.0.1:%d/%s"%(P,s)} for s in L}},open(h+'/ob/settings.json','w'))
    env[n]={'PATH':'/usr/local/bin:/usr/bin:/bin','HOME':h,'ONLYBASH_HOME':h+'/ob','ENABLE_TOOL_SEARCH':v,'ONLYBASH_MAX_RETRIES':'0','LANG':'C.UTF-8'}
stop=False
def kill():
    for n in arms: subprocess.run([D+'ob.sh','daemon','stop'],env=env[n],cwd=D+'proj',capture_output=True)
    srv.kill()
try:
    time.sleep(1)
    for rep in range(first,first+int(reps)):
        for k,(id,server,prompt,right,solved) in enumerate(T):
            for arm in (('whole','name') if (rep+k)%2==0 else ('name','whole')):
                web('/reset',b''); t0=time.time()
                p=subprocess.run([D+'ob.sh','-p',prompt,'--output-format','stream-json','--verbose','--permission-mode','dontAsk','--allowedTools','mcp__files,mcp__github,mcp__browser','--disallowedTools','Bash,WebFetch,WebSearch,Agent'],env=env[arm],cwd=D+'proj',capture_output=True,text=True,stdin=subprocess.DEVNULL,timeout=300)
                ev=[]
                for l in p.stdout.split('\n'):
                    try: ev.append(json.loads(l))
                    except ValueError: pass
                state=web('/state'); res=next((e for e in ev if e.get('type')=='result'),{})
                uses=[(c['name'],c['input']) for e in ev if e.get('type')=='assistant' for c in e['message']['content'] if c.get('type')=='tool_use']
                errs=sum(1 for e in ev if e.get('type')=='user' and isinstance(e['message']['content'],list) for c in e['message']['content'] if c.get('type')=='tool_result' and c.get('is_error'))
                full=['mcp__%s__%s'%(server,r) for r in right]; hit=[u for u in uses if u[0] in full]
                u=res.get('usage') or {}
                row={"id":id,"server":server,"arm":arm,"rep":rep,"right":bool(hit),"valid":bool(hit) and bad(L[server][hit[0][0].split('__')[2]]['inputSchema'],hit[0][1]) is None,
                 "solved":bool(solved((res.get('result') or '').replace(',','').replace(SIZE,'@SIZE'),state)) if id=='F2' else bool(solved(res.get('result') or '',state)),
                 "requests":res.get('num_turns'),"input":u.get('input_tokens',0)+u.get('cache_read_input_tokens',0)+u.get('cache_creation_input_tokens',0),"output":u.get('output_tokens',0),"errors":errs,
                 "looked":sum(1 for x in uses if x[0]=='mcp'),"seconds":round(time.time()-t0,1),"exit":p.returncode,"calls":uses,"answer":(res.get('result') or '')[:400],"fault":(res.get('errors') or None) or (p.stderr[-300:] if p.returncode else None)}
                open(out,'a').write(json.dumps(row)+'\n'); print(id,arm,rep,{x:row[x] for x in('right','valid','solved','requests','input','errors','looked','exit')},flush=True)
                if '429' in (p.stderr+json.dumps(res.get('errors') or '')): print('STOP: 429'); stop=True; break
            if stop: break
        if stop: break
finally: kill()

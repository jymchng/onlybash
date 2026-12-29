# st.py PORT DIR: a stand-in for /v1/chat/completions. A prompt holds "NAME x @@[step, ...]"; each step is one reply:
# {"calls":[{"name":..,"args":{..}}]}, {"text":..}, with "sleep": s, "tok": prompt tokens, "hang": true. Later messages are answered "Heard".
# DIR/mode: "ok"; "down"; "limit N S": N requests in S seconds, the others get 429 with Retry-After; "slow S". DIR/log: a JSON line per request.
import json,re,sys,time,http.server,threading,os
D=sys.argv[2]; L=threading.Lock(); win=[]; flying=0; T0=time.time()
def text(m):
    c=m.get('content') or ''
    return c if isinstance(c,str) else '\n'.join(p.get('text','') for p in c if p.get('type')=='text')
class H(http.server.BaseHTTPRequestHandler):
    protocol_version='HTTP/1.1'
    def log_message(self,*a): pass
    def out(self,code,o,**h):
        b=json.dumps(o).encode(); self.send_response(code); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b)))
        for k,v in h.items(): self.send_header(k.replace('_','-'),str(v))
        self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out(200,{"object":"list","data":[{"id":m,"object":"model"} for m in("standin-1","standin-2")]})
    def do_POST(self):
        global flying
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ms=[m for m in r['messages'] if m['role']!='system']
        at=None
        for i in range(len(ms)-1,-1,-1):
            if ms[i]['role']=='user' and '@@[' in text(ms[i]): at=i; break
        name='?'; step=None; t=text(ms[-1])
        if at is not None:
            u=text(ms[at]); steps=[]
            for m in re.finditer(r'NAME (\S+) @@\[',u):
                try: steps,_=json.JSONDecoder().raw_decode(u[m.end()-1:]); name=m[1]; break
                except ValueError: pass
            done=sum(m['role']=='assistant' for m in ms[at+1:])
            step=steps[done] if done<len(steps) else None
        side=not r.get('tools')
        mode=open(D+'/mode').read().split() if os.path.exists(D+'/mode') else ['ok']
        now=time.time(); code=200; ra=0
        with L:
            if mode[0]=='down': code=503
            if mode[0]=='limit':
                n,s=int(mode[1]),float(mode[2]); win[:]=[x for x in win if x>now-s]
                if len(win)>=n: code=429; ra=max(1,int(win[0]+s-now+.99)) if len(mode)<4 else 0
                else: win.append(now)
            flying+=code==200; f=flying
        ent={"t":round(now-T0,2),"name":name,"code":code,"flying":f,"side":side,"model":r['model'],"msgs":len(ms),"step":step,"last":re.sub(r'<system-reminder>.*?</system-reminder>','',t,flags=re.S).strip()[:600] if ms[-1]['role']=='user' else '('+ms[-1]['role']+') '+t[:300]}
        def log():
            with L: open(D+'/log','a').write(json.dumps(ent)+'\n')
        if code!=200:
            log(); return self.out(code,{"error":{"message":"Rate limit reached" if code==429 else "Service unavailable"}},**({"Retry_After":ra} if ra else {}))
        try:
            if side:
                step={"text":'{"decision":"allow"}' if 'call_to_judge' in t else 'A title'}
            if step is None: step={"text":"Heard: "+ent["last"][:200]}
            if mode[0]=='slow': time.sleep(float(mode[1]))
            if step.get('hang'): log(); time.sleep(3600); return
            time.sleep(step.get('sleep',.05))
            n=step.get('tok',100); us={"prompt_tokens":n,"completion_tokens":0,"total_tokens":n}
            msg={"role":"assistant","content":step.get('text','')}
            if step.get('calls'): msg["tool_calls"]=[{"index":i,"id":f"c{len(ms)}_{i}","type":"function","function":{"name":c['name'],"arguments":json.dumps(c['args'])}} for i,c in enumerate(step['calls'])]
            fin="tool_calls" if step.get('calls') else "stop"; log()
            if not r.get('stream'):
                m=dict(msg); return self.out(200,{"id":"x","object":"chat.completion","model":r['model'],"choices":[{"index":0,"message":m,"finish_reason":fin}],"usage":us})
            b=''.join('data: '+(o if isinstance(o,str) else json.dumps(o))+'\n\n' for o in({"id":"x","object":"chat.completion.chunk","model":r['model'],"choices":[{"index":0,"delta":msg}]},{"id":"x","object":"chat.completion.chunk","model":r['model'],"choices":[{"index":0,"delta":{},"finish_reason":fin}],"usage":us},"[DONE]")).encode()
            self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
        except (BrokenPipeError,ConnectionResetError): ent["gone"]=1; log()
        finally:
            with L: flying-=1
class S(http.server.ThreadingHTTPServer): request_queue_size=256; daemon_threads=True
S(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

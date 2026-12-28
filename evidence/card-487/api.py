# api.py PORT [strict]: an OpenAI-compatible stand-in model. "run: CMD" in the last prompt calls bash, "call: NAME JSON" a tool, "wait: N" answers after
# N seconds; several of them, joined by " ;; ", are done one after the other. The tokens it reports are read from the file `tokens` beside it, if there
# is one. "strict" refuses a tool's schema in the words of the OpenAI API.
import json,os,re,sys,time,http.server
here=os.path.dirname(os.path.abspath(__file__))
def refused(s,at=()):
    if not isinstance(s,dict): return None
    if not at:
        if s.get("type")!="object" or any(k in s for k in("oneOf","anyOf","allOf","enum","not")): return "schema must have type 'object' and not have 'oneOf'/'anyOf'/'allOf'/'enum'/'not' at the top level."
        if not isinstance(s.get("properties"),dict): return "In context=(), object schema missing properties."
    if s.get("type")=="array" and "items" not in s: return "In context=%s, array schema missing items."%(at,)
    for k,v in (s.get("properties") or {}).items():
        why=refused(v,at+("properties",k))
        if why: return why
    return refused(s["items"],at+("items",)) if "items" in s else None
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,o,code=200):
        b=json.dumps(o).encode(); self.send_response(code); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out({"object":"list","data":[{"id":"standin-1","object":"model"}]})
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ms=r['messages']
        if "strict" in sys.argv:
            for i,t in enumerate(r.get("tools",[])):
                why=refused(t["function"].get("parameters",{}))
                if why: return self.out({"error":{"message":"Invalid schema for function '%s': %s"%(t["function"]["name"],why),"type":"invalid_request_error","param":"tools[%d].function.parameters"%i,"code":"invalid_function_parameters"}},400)
        def text(m): c=m.get('content') or ''; return c if isinstance(c,str) else ' '.join(p.get('text','') for p in c)
        if not r.get("tools") and '"decision"' in text(ms[0]):
            call=text(ms[-1]).split('"call_to_judge"')[-1]
            open(here+"/judged","a").write(call+"\n")
            v={"decision":"block","rule":"Plan Mode","reason":"make tidy rewrites notes.txt, a file of the project."} if "tidy" in call else {"decision":"allow","rule":"","reason":""}
            return self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":{"role":"assistant","content":json.dumps(v)},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}})
        msg={"role":"assistant","content":""}; users=[i for i,m in enumerate(ms) if m['role']=='user' and re.search(r'(run|call|wait): ',text(m))]
        at=users[-1] if users else 0; said=re.sub(r'<system-reminder>.*?</system-reminder>','',text(ms[at]),flags=re.S).strip()
        steps=[s.strip() for s in said.split('\n')[0].split(' ;; ')] if users else []; done=sum(m['role']=='tool' for m in ms[at+1:])
        last=text(ms[-1]); later=any(m['role']=='assistant' and not m.get('tool_calls') for m in ms[at+1:])
        if 'summary' in last.lower() and ms[-1]['role']=='user': msg['content']="<summary>The person asked for a change of the shop and it was made.</summary>"
        elif not later and done<len(steps) and ms[-1]['role']!='assistant':
            s=steps[done]
            if 'wait: ' in s: n,_,s=s.split('wait: ',1)[1].partition(' '); time.sleep(float(n))
            m=re.search(r'(run|call): (.*)',s)
            name,args=("bash",json.dumps({"command":m[2]})) if m and m[1]=="run" else m[2].split(' ',1) if m else (None,None)
            if name: msg['tool_calls']=[{"index":0,"id":"c%d_%d"%(at,done),"type":"function","function":{"name":name,"arguments":args}}]
            else: msg['content']="Done waiting."
        else: msg['content']="Done." if done else "Hello from the stand-in."
        fin='tool_calls' if 'tool_calls' in msg else 'stop'
        try: n=int(open(here+"/tokens").read())
        except OSError: n=100
        u={"prompt_tokens":n,"completion_tokens":20,"total_tokens":n+20}
        if r.get('stream'):
            self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
            for c in ({"delta":msg,"finish_reason":None},{"delta":{},"finish_reason":fin}):
                self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[dict(index=0,**c)],"usage":u}).encode()+b'\n\n')
            self.wfile.write(b'data: [DONE]\n\n')
        else: self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":msg,"finish_reason":fin}],"usage":u})
http.server.HTTPServer.allow_reuse_address=True
http.server.HTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

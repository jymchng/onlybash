# sim.py PORT: an OpenAI-compatible stand-in model. The prompt picks the answer.
import json,re,sys,time,http.server
PLAN="# Mend the parser\n\n1. Read `parser.go` and its test\n2. Return an error for an empty name\n3. Run `go test ./parser`"
FLOW="""export const meta = { name: 'triage', description: 'Look at two issues', phases: [{ title: 'Read' }] }
phase('Read')
const notes = await pipeline(['12', '14'], id => agent('Read issue ' + id + ' and say what it needs.', { label: 'issue ' + id }))
return notes.filter(Boolean).join('\\n')"""
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,o):
        b=json.dumps(o).encode(); self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out({"object":"list","data":[{"id":"standin-1","object":"model"}]})
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ms=r['messages']; last=ms[-1]
        def text(m): c=m.get('content') or ''; return c if isinstance(c,str) else ' '.join(p.get('text','') for p in c)
        msg={"role":"assistant","content":""}; raw=text(last); t=re.sub(r'<system-reminder>.*?</system-reminder>','',raw,flags=re.S).strip()
        def call(n,a): msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":n,"arguments":json.dumps(a)}}]
        whole='\n'.join(text(m) for m in ms if m['role']=='user'); user=last['role']=='user'; tools=sum(m['role']=='tool' for m in ms)
        if 'Read issue ' in whole and 'flow' not in whole:
            n=re.search(r'Read issue (\d+)',whole).group(1)
            steps=[('todo_write',{"todos":[{"content":"Read the issue","status":"completed","activeForm":"Reading the issue"},{"content":"Try it out","status":"in_progress","activeForm":"Trying it out"}]}),('bash',{"command":"printf 'title: empty name\\nstate: open\\nlabels: bug\\nbody: it panics\\n'"}),('bash',{"command":"ls no-such-file-"+n}),('bash',{"command":"sleep %d"%(6 if n=='12' else 60)})]
            if tools<len(steps): call(*steps[tools])
            else: msg['content']="Issue "+n+" needs a test for an empty name."
        elif 'Look it up' in whole and 'ask an agent' not in whole:
            if tools==0: call('bash',{"command":"forbidden-thing 7"})
            else: msg['content']="I may not look."
        elif user and 'ask an agent' in t: call('task',{"agent_id":"Explore","input":"Look it up","description":"look"})
        elif user and 'too much' in t:
            b=b'{"error":{"message":"max_tokens is too large","type":"invalid_request_error"}}'; self.send_response(400); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b); return
        elif user and 'flow' in t: call('workflow',{"script":FLOW})
        elif user and 'bg: ' in t: call('bash',{"command":t.split('bg: ',1)[1].split('\n')[0],"run_in_background":True})
        elif user and 'run: ' in t: call('bash',{"command":t.split('run: ',1)[1].split('\n')[0]})
        elif user and ('wants a plan' in raw or 'Plan mode is on' in raw): call('exit_plan_mode',{"plan":PLAN})
        elif user and 'notes' in t: call('mcp__notes__read',{})
        elif last['role']=='tool': msg['content']="Done." if 'bg' not in whole else "It runs in the background."
        elif 'ackground command' in t: msg['content']="The build has ended well."
        else: msg['content']="Hello from the stand-in."
        fin='tool_calls' if 'tool_calls' in msg else 'stop'; u={"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}
        if r.get('stream'):
            self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
            for c in ({"delta":msg,"finish_reason":None},{"delta":{},"finish_reason":fin}):
                self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[dict(index=0,**c)],"usage":u}).encode()+b'\n\n')
            self.wfile.write(b'data: [DONE]\n\n')
        else: self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":msg,"finish_reason":fin}],"usage":u})
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

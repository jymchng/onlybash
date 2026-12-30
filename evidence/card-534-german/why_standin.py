# why_standin.py PORT: a stand-in model (chat completions). "run: CMD" calls bash, "status N" answers with that HTTP status, "half" breaks off in the middle of an answer, all else is a short answer. Each request says 1000 input tokens.
import http.server,json,sys
WORDS={401:'invalid api key',402:'credit used up',404:'no such model',503:'overloaded'}
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def send(self,code,kind,body):
        self.send_response(code); self.send_header('Content-Type',kind); self.send_header('Content-Length',str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_GET(self): self.send(200,'application/json',b'{"object":"list","data":[{"id":"standin-1","object":"model"}]}')
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); last=r['messages'][-1]; c=last.get('content') or ''
        t=c if isinstance(c,str) else '\n'.join(p.get('text','') for p in c)
        if last['role']=='user' and 'status ' in t:
            n=int(t.split('status ')[1][:3]); return self.send(n,'application/json',json.dumps({"error":{"message":WORDS[n]}}).encode())
        if last['role']=='user' and 'half' in t:
            return self.send(200,'text/event-stream',b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":{"content":"The first half of an answer,"},"finish_reason":None}]}).encode()+b'\n\n')
        cmd=t.split('run: ',1)[1].split('\n')[0] if last['role']=='user' and 'run: ' in t else None
        d={"tool_calls":[{"index":0,"id":f"c{len(r['messages'])}","type":"function","function":{"name":"bash","arguments":json.dumps({"command":cmd})}}]} if cmd else {"content":"Done."}
        ev=[{"choices":[{"index":0,"delta":d,"finish_reason":None}]},{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls" if cmd else "stop"}]},{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":10,"total_tokens":1010}}]
        self.send(200,'text/event-stream',''.join('data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1",**e})+'\n\n' for e in ev).encode()+b'data: [DONE]\n\n')
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

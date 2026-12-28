# As the stand-in of the round, and "later: CMD" calls bash in the background, "pay " the MCP tool. PORT: an OpenAI-compatible stand-in model. The last user text picks the answer: "run: CMD" calls bash, "long" writes many lines.
import json,re,sys,http.server
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,o):
        b=json.dumps(o).encode(); self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out({"object":"list","data":[{"id":"standin-1","object":"model"}]})
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ms=r['messages']; last=ms[-1]
        def text(m): c=m.get('content') or ''; return c if isinstance(c,str) else ' '.join(p.get('text','') for p in c)
        msg={"role":"assistant","content":""}; t=re.sub(r'<system-reminder>.*?</system-reminder>','',text(last),flags=re.S).strip()
        if last['role']=='user' and 'run: ' in t:
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"bash","arguments":json.dumps({"command":t.split('run: ',1)[1].split('\n')[0]})}}]
        elif last['role']=='user' and 'later: ' in t:
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"bash","arguments":json.dumps({"command":t.split('later: ',1)[1].split('\n')[0],"run_in_background":True,"description":"wait"})}}]
        elif last['role']=='user' and 'pay ' in t:
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"mcp__bank__pay","arguments":json.dumps({"to":"acme"})}}]
        elif last['role']=='tool': msg['content']="The command said: "+t[:200]
        elif 'long' in t: msg['content']='\n'.join('Line %d of a long answer.'%i for i in range(80))
        else: msg['content']="Hello from the stand-in. You said: "+t[-60:]
        fin='tool_calls' if 'tool_calls' in msg else 'stop'; u={"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}
        if r.get('stream'):
            self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
            for c in ({"delta":msg,"finish_reason":None},{"delta":{},"finish_reason":fin}):
                self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[dict(index=0,**c)],"usage":u}).encode()+b'\n\n')
            self.wfile.write(b'data: [DONE]\n\n')
        else: self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":msg,"finish_reason":fin}],"usage":u})
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

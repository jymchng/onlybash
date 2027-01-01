# sim.py PORT LOG: an OpenAI-compatible stand-in model. The prompt picks the answer; LOG gets what each request asked for.
import json,re,sys,time,http.server
LOG=sys.argv[2]
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,o,status=200,head={}):
        b=json.dumps(o).encode(); self.send_response(status); self.send_header('Content-Type','application/json')
        for k,v in head.items(): self.send_header(k,v)
        self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def no(self,status,text,**more):
        open(LOG,'a').write('  -> %d %s\n'%(status,text[:150])); self.out({"error":dict({"message":text,"type":"invalid_request_error"},**more)},status)
    def do_GET(self): self.out({"object":"list","data":[{"id":"standin-1","object":"model"},{"id":"standin-2","object":"model"}]})
    def do_POST(self):
        raw=self.rfile.read(int(self.headers['Content-Length'])); r=json.loads(raw); ms=r['messages']; last=ms[-1]
        def text(m): c=m.get('content') or ''; return c if isinstance(c,str) else ' '.join(p.get('text','') for p in c)
        most=r.get('max_tokens') or r.get('max_completion_tokens') or 0
        t=re.sub(r'<system-reminder>.*?</system-reminder>','',text(last),flags=re.S).strip()
        whole='\n'.join(text(m) for m in ms if m['role']=='user'); user=last['role']=='user'; tools=sum(m['role']=='tool' for m in ms)
        pics=raw.count(b'"image_url"')
        open(LOG,'a').write('asks for %d tokens, temperature %s, pictures %d: %s\n'%(most,r.get('temperature'),pics,t[:40].replace('\n',' ')))
        if 'credit' in t and most>5123: return self.no(402,"This request requires more credits, or fewer max_tokens. You requested up to %d tokens, but can only afford 5123."%most)
        if 'rate' in t and user and 'limited' in t: return self.out({"error":{"message":"Rate limit reached for standin-1. Please try again in 1h0m0s.","type":"requests","code":"rate_limit_exceeded"}},429,{'Retry-After':'3600'})
        if 'credit' not in t and most>16384: return self.no(400,"max_tokens is too large: %d. This model supports at most 16384 completion tokens, whereas you provided %d."%(most,most))
        if pics: return self.no(404,"No endpoints found that support image input")
        msg={"role":"assistant","content":""}
        def call(n,a): msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":n,"arguments":json.dumps(a)}}]
        used=100
        if 'Count the files' in whole and 'use the skill' not in whole:
            if tools==0: call('bash',{"command":"sleep 5; ls | wc -l"})
            else: msg['content']="There are 2 files."
        elif user and 'use the skill' in t: call('skill',{"name":"count"})
        elif user and 'run: ' in t: call('bash',{"command":t.split('run: ',1)[1].split('\n')[0]})
        elif user and 'notes over ' in t: call('mcp__%s__read'%re.search(r'notes over (\w+)',t).group(1),{})
        elif user and 'spend it all' in t: call('bash',{"command":"echo one"}); used=400000
        elif last['role']=='tool' and 'spend it all' in whole: call('bash',{"command":"echo again"}); used=400000
        elif last['role']=='tool': msg['content']="It says: "+t[:80]
        elif 'long' in t: msg['content']="That was a long one."; used=250000
        else: msg['content']="Hello from the stand-in."
        if t.startswith('<conversation>') or 'Your task is to create' in t: msg={"role":"assistant","content":"Summary: a long talk about the parser."}
        fin='tool_calls' if 'tool_calls' in msg else 'stop'; u={"prompt_tokens":used,"completion_tokens":20,"total_tokens":used+20}
        if r.get('stream'):
            self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
            for c in ({"delta":msg,"finish_reason":None},{"delta":{},"finish_reason":fin}):
                self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[dict(index=0,**c)],"usage":u}).encode()+b'\n\n')
            self.wfile.write(b'data: [DONE]\n\n')
        else: self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":msg,"finish_reason":fin}],"usage":u})
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

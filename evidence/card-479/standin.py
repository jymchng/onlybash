# standin.py PORT LOG: a stand-in for both protocols (/v1/messages and /v1/chat/completions) that breaks off.
# The last prompt picks the way: "nothing", "headers", "cut" (in the text), "toolcut" (in a tool call), "late" (all but the end marker), "slow" (26 s late), "drip" (forty lines in 10 s).
# "WAY always" does it each time, else only for the first request of that prompt. "run: CMD" calls bash. Each request goes to LOG.
import json,re,sys,time,socket,http.server,threading
seen={}; L=threading.Lock()
P1="The first paragraph is whole. It has two sentences.\n\n"; P2="The second paragraph is whole as well.\n\n"
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def do_GET(self):
        b=b'{"object":"list","data":[{"id":"standin-1","object":"model"}]}'; self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def ev(self,o,kind=None):
        self.wfile.write(((f"event: {kind}\n" if kind else "")+"data: "+(o if isinstance(o,str) else json.dumps(o))+"\n\n").encode()); self.wfile.flush()
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ant='messages' in self.path; ms=[m for m in r['messages'] if m['role']!='system']
        def text(m):
            c=m.get('content') or ''
            return c if isinstance(c,str) else '\n'.join(p.get('text','') or (p.get('content') if isinstance(p.get('content'),str) else json.dumps(p.get('content',''))) for p in c if p.get('type') in('text','tool_result'))
        clean=lambda s: re.sub(r'<system-reminder>.*?</system-reminder>','',s,flags=re.S).strip()
        last=ms[-1]; t=clean(text(last)); tool=last['role']=='tool' or (not isinstance(last.get('content'),str) and any(p.get('type')=='tool_result' for p in last['content']))
        m=None if tool else re.search(r'\b(nothing|headers|cut|toolcut|late|slow|drip)\b( always)?',t)
        with L:
            k=t[:200]; seen[k]=seen.get(k,0)+1; n=seen[k]
            open(sys.argv[2],'a').write(f"{time.strftime('%H:%M:%S')} {'anthropic' if ant else 'openai'} n={n} tool={tool} roles={'/'.join(x['role'][0] for x in ms)} last={t[:90]!r}\n")
        way=m and (m[2] or n==1) and m[1]
        if way=='nothing': return self.hold()
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers(); self.wfile.flush()
        if way=='headers': return self.hold()
        if way=='slow': time.sleep(26)
        cmd=t.split('run: ',1)[1].split('\n')[0] if 'run: ' in t and not tool else None
        body="The command said: "+t[:200] if tool else P1+P2+f"The end. This was request {n}."
        args=json.dumps({"command":cmd}) if cmd else ''
        if ant:
            self.ev({"type":"message_start","message":{"id":"m","model":"standin-1","role":"assistant","usage":{"input_tokens":100}}},'message_start')
            self.ev({"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}},'content_block_start')
            tx=lambda s: self.ev({"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":s}},'content_block_delta')
        else:
            ch=lambda d,f=None: self.ev({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":d,"finish_reason":f}]})
            tx=lambda s: ch({"content":s})
        if way=='cut': tx(P1); time.sleep(.5); tx("The second par"); time.sleep(2); return self.cut()
        if way=='drip':
            for i in range(1,41): tx(f'Line {i} of forty.\n\n'); time.sleep(.25)
        tx("I run it.\n" if cmd else body)
        if ant: self.ev({"type":"content_block_stop","index":0},'content_block_stop')
        if cmd:
            half=args[:len(args)//2] if way=='toolcut' else args
            if ant:
                self.ev({"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":f"c{len(ms)}","name":"bash","input":{}}},'content_block_start')
                self.ev({"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":half}},'content_block_delta')
            else: ch({"tool_calls":[{"index":0,"id":f"c{len(ms)}","type":"function","function":{"name":"bash","arguments":half}}]})
            if way=='toolcut': time.sleep(2); return self.cut()
            if ant: self.ev({"type":"content_block_stop","index":1},'content_block_stop')
        if ant: self.ev({"type":"message_delta","delta":{"stop_reason":"tool_use" if cmd else "end_turn"},"usage":{"output_tokens":20}},'message_delta')
        else: ch({},"tool_calls" if cmd else "stop")
        if way=='late': time.sleep(1); return self.cut()
        self.ev({"type":"message_stop"},'message_stop') if ant else self.ev("[DONE]")
        self.close_connection=True
    def cut(self): # a reset, not an end
        self.connection.setsockopt(socket.SOL_SOCKET,socket.SO_LINGER,b'\1\0\0\0\0\0\0\0'); self.connection.close(); self.close_connection=True
        try: self.wfile.close()
        except Exception: pass
        self.wfile=open('/dev/null','wb')
    def hold(self):
        try: self.connection.recv(1)
        except OSError: pass
        self.close_connection=True
class S(http.server.ThreadingHTTPServer): address_family=socket.AF_INET6 if len(sys.argv)>3 else socket.AF_INET
S((sys.argv[3] if len(sys.argv)>3 else '127.0.0.1',int(sys.argv[1])),H).serve_forever()

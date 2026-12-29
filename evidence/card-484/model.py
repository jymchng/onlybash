# model.py PORT: an OpenAI-compatible stand-in model. The last user text picks the answer:
# "run: CMD" calls bash, "ask:" asks a question, "slow N" writes N words slowly, "attack" is an answer that is hostile text,
# "mega" one with a line of 1 MB, "door" calls the tool of door.py.
import json,re,sys,time,http.server
ATTACK = open(sys.argv[2]).read() if len(sys.argv)>2 else ''
QUESTION={"questions":[{"question":"Which color for <b>the door</b>?","header":"Color","multiSelect":False,"options":[{"label":"Red","description":"loud"},{"label":"Blue","description":"calm"}]}]}
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def do_GET(self):
        b=b'{"object":"list","data":[{"id":"standin-1","object":"model"}]}'; self.send_response(200); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); last=r['messages'][-1]; n=len(r['messages'])
        c=last.get('content') or ''; c=c if isinstance(c,str) else ' '.join(p.get('text','') for p in c)
        t=re.sub(r'<system-reminder>.*?</system-reminder>','',c,flags=re.S).strip(); parts=[]; call=None
        if last['role']=='user' and 'run: ' in t: call=('bash',{"command":t.split('run: ',1)[1].split('\n')[0]})
        elif last['role']=='user' and 'ask:' in t: call=('ask_user_question',QUESTION)
        elif last['role']=='user' and 'door' in t: call=('mcp__door__open',{})
        elif last['role']=='tool': parts=['The tool said: ',t[:120]]
        elif t.startswith('slow '): parts=['word%d '%i for i in range(int(t.split()[1]))]
        elif 'mega' in t: parts=['y'*1000000,' END-OF-MEGA']
        elif 'attack' in t: parts=[ATTACK]
        else: parts=['You said: ',t[-60:]]
        fin='tool_calls' if call else 'stop'; u={"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}
        ds=[{"tool_calls":[{"index":0,"id":"c%d"%n,"type":"function","function":{"name":call[0],"arguments":json.dumps(call[1])}}]}] if call else [{"content":p} for p in parts]
        if not r.get('stream'):
            m={"role":"assistant","content":"" if call else ''.join(parts)}; m.update({"tool_calls":ds[0]["tool_calls"]} if call else {})
            b=json.dumps({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":m,"finish_reason":fin}],"usage":u}).encode()
            self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b); return
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
        try:
            for d in ds+[{}]:
                self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":d,"finish_reason":None if d else fin}],"usage":u}).encode()+b'\n\n'); self.wfile.flush()
                if t.startswith('slow ') and d: time.sleep(.25)
            self.wfile.write(b'data: [DONE]\n\n')
        except OSError: pass
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

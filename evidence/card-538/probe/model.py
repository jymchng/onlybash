# model.py PORT LOG: one stand-in model with OpenAI's and Anthropic's address, so that both programs get the same answers.
import json,re,sys,time,http.server
def text(c): return c if isinstance(c,str) else ' '.join(p.get('text','') if p.get('type')!='tool_result' else text(p.get('content') or '') for p in c or [])
def clean(t): return re.sub(r'<system-reminder>.*?</system-reminder>','',t,flags=re.S).strip()
def answer(last,istool,n):
    """-> list of blocks: ('think',t) ('text',t) ('call',id,name,input)"""
    t=clean(last)
    if 'Write only the analysis and the summary' in t: time.sleep(5) # a summary takes time
    if istool:
        if 'thinkonly' in t: return [('think','I only thought.')]
        return [('text','The command said: '+t[:200])]
    if 'run: ' in t: return [('call','toolu_%d'%n,'BASH',{"command":t.split('run: ',1)[1].split('\n')[0],"description":"Run it"})]
    if 'text+run' in t: return [('text','FIRSTPART of the answer.'),('call','toolu_%d'%n,'BASH',{"command":"echo thinkonly","description":"Run it"})]
    if 'calls: ' in t: return [('call','toolu_%d_%d'%(n,i),nm,a) for i,(nm,a) in enumerate(json.loads(t.split('calls: ',1)[1].split('\n')[0]))]
    if 'slowly' in t: time.sleep(6); return [('text','Slow answer.')]
    if 'long' in t: return [('text','\n'.join('Line %d of a long answer.'%i for i in range(80)))]
    return [('text','Hello from the stand-in. You said: '+t[-60:])]
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,o):
        b=json.dumps(o).encode(); self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out({"object":"list","data":[{"id":"standin-1","object":"model","type":"model"}]})
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); ms=r['messages']
        if '/messages' not in self.path: open(sys.argv[2],"a").write(json.dumps(r)+"\n") # only OnlyBash's own requests are kept
        if 'count_tokens' in self.path: return self.out({"input_tokens":100})
        anth='/messages' in self.path; last=ms[-1]; users=[m for m in ms if m['role'] in('user','tool')]
        while anth and last['role'] not in ('user',): ms=ms[:-1]; last=ms[-1]
        istool=last['role']=='tool' or anth and not isinstance(last['content'],str) and any(p.get('type')=='tool_result' for p in last['content'])
        # a goal is judged by a request without tools: not met twice, then met
        if 'GOALWORD' in json.dumps(ms) and not r.get('tools'):
            H.n=getattr(H,'n',0)+1; met=H.n%3==0; why='all is there' if met else 'nothing shows it yet, try %d'%(H.n%3)
            if 'NEVERWORD' in json.dumps(ms): met=False; why='there is no such file and it may not be made'
            b=[('text',json.dumps({"impossible":'NEVERWORD' in json.dumps(ms),"ok":met,"met":met,"reason":why}))]
            if anth: return self.anth(r,b,False)
        else: b=None
        bl=b or answer(text(last['content']),istool,len(ms)); call=any(b[0]=='call' for b in bl)
        bl=[(b[0],b[1],('Bash' if anth else 'bash') if b[2]=='BASH' else b[2],b[3]) if b[0]=='call' else b for b in bl]
        if anth: return self.anth(r,bl,call)
        msg={"role":"assistant","content":""}
        for b in bl:
            if b[0]=='think': msg['reasoning_content']=b[1]
            if b[0]=='text': msg['content']+=b[1]
            if b[0]=='call': msg.setdefault('tool_calls',[]).append({"index":len(msg.get('tool_calls',[])),"id":b[1],"type":"function","function":{"name":b[2],"arguments":json.dumps(b[3])}})
        fin='tool_calls' if call else 'stop'; u={"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}
        if not r.get('stream'): return self.out({"id":"x","object":"chat.completion","model":"standin-1","choices":[{"index":0,"message":msg,"finish_reason":fin}],"usage":u})
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
        for c in ({"delta":msg,"finish_reason":None},{"delta":{},"finish_reason":fin}):
            self.wfile.write(b'data: '+json.dumps({"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[dict(index=0,**c)],"usage":u}).encode()+b'\n\n')
        self.wfile.write(b'data: [DONE]\n\n')
    def anth(self,r,bl,call):
        con=[{"type":"thinking","thinking":b[1],"signature":"c2ln"} if b[0]=='think' else {"type":"text","text":b[1]} if b[0]=='text' else {"type":"tool_use","id":b[1],"name":b[2],"input":b[3]} for b in bl]
        m={"id":"msg_%d"%time.time_ns(),"type":"message","role":"assistant","model":r['model'],"content":con,"stop_reason":"tool_use" if call else "end_turn","stop_sequence":None,"usage":{"input_tokens":100,"output_tokens":20}}
        if not r.get('stream'): return self.out(m)
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
        def ev(k,**d): self.wfile.write(('event: %s\ndata: %s\n\n'%(k,json.dumps(dict(type=k,**d)))).encode())
        ev('message_start',message=dict(m,content=[],stop_reason=None))
        for i,b in enumerate(con):
            k=b['type']; empty={"thinking":{"type":k,"thinking":"","signature":""},"text":{"type":k,"text":""},"tool_use":dict(b,input={})}[k]
            ev('content_block_start',index=i,content_block=empty)
            if k=='thinking': ev('content_block_delta',index=i,delta={"type":"thinking_delta","thinking":b['thinking']}); ev('content_block_delta',index=i,delta={"type":"signature_delta","signature":b['signature']})
            if k=='text': ev('content_block_delta',index=i,delta={"type":"text_delta","text":b['text']})
            if k=='tool_use': ev('content_block_delta',index=i,delta={"type":"input_json_delta","partial_json":json.dumps(b['input'])})
            ev('content_block_stop',index=i)
        ev('message_delta',delta={"stop_reason":m['stop_reason'],"stop_sequence":None},usage={"output_tokens":20}); ev('message_stop')
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

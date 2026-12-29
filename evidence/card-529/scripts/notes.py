# notes.py PORT LOG: an MCP server over the older HTTP+SSE transport (/sse) and over WebSocket (/ws), by hand, with nothing of OnlyBash's in it.
import base64,hashlib,json,queue,struct,sys,threading,http.server
LOG=sys.argv[2]; open_={}; lock=threading.Lock()
def note(s):
    with lock: open(LOG,'a').write(s+'\n')
def answer(m,way):
    note(way+' '+str(m.get('method','an answer')))
    if 'id' not in m or 'method' not in m: return None
    r={'initialize':lambda:{"protocolVersion":m['params'].get('protocolVersion','2024-11-05'),"capabilities":{"tools":{}},"serverInfo":{"name":"notes-"+way,"version":"1"}},
       'tools/list':lambda:{"tools":[{"name":"read","description":"Reads the notes","inputSchema":{"type":"object","properties":{}}}]},
       'tools/call':lambda:{"content":[{"type":"text","text":"buy milk (read over "+way+")"}]},'ping':lambda:{}}.get(m['method'])
    return {"jsonrpc":"2.0","id":m['id'],"result":r()} if r else {"jsonrpc":"2.0","id":m['id'],"error":{"code":-32601,"message":"Method not found"}}
class H(http.server.BaseHTTPRequestHandler):
    protocol_version='HTTP/1.1'
    def log_message(self,*a): pass
    def do_GET(self):
        if self.path=='/ws': return self.ws()
        if self.path!='/sse': return self.send_error(404)
        q=queue.Queue(); key=str(id(q)); open_[key]=q
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.send_header('Connection','close'); self.end_headers()
        self.wfile.write(('event: endpoint\ndata: /messages?session='+key+'\n\n').encode()); note('sse opened')
        try:
            while True:
                try: m=q.get(timeout=5); self.wfile.write(('event: message\ndata: '+json.dumps(m)+'\n\n').encode())
                except queue.Empty: self.wfile.write(b': still here\n\n')
        except OSError: note('sse closed')
        self.close_connection=True
    def do_POST(self):
        b=self.rfile.read(int(self.headers.get('Content-Length',0))); q=open_.get(self.path.partition('session=')[2])
        if not q: return self.send_error(405 if self.path in('/sse','/ws') else 404)
        a=answer(json.loads(b),'sse'); self.send_response(202); self.send_header('Content-Length','0'); self.end_headers()
        if a: q.put(a)
    def ws(self):
        k=self.headers['Sec-WebSocket-Key']; ask=self.headers.get('Sec-WebSocket-Protocol')
        self.send_response(101); self.send_header('Upgrade','websocket'); self.send_header('Connection','Upgrade')
        self.send_header('Sec-WebSocket-Accept',base64.b64encode(hashlib.sha1((k+'258EAFA5-E914-47DA-95CA-C5AB0DC85B11').encode()).digest()).decode())
        if ask: self.send_header('Sec-WebSocket-Protocol',ask.split(',')[0].strip())
        self.end_headers(); self.wfile.flush(); note('ws opened, subprotocol '+str(ask)); self.close_connection=True
        def send(op,d):
            n=len(d); self.wfile.write(bytes([0x80|op])+(bytes([n]) if n<126 else bytes([126])+struct.pack('>H',n) if n<65536 else bytes([127])+struct.pack('>Q',n))+d); self.wfile.flush()
        text=b''
        while True:
            h=self.rfile.read(2)
            if len(h)<2: break
            n=h[1]&127
            if n==126: n=struct.unpack('>H',self.rfile.read(2))[0]
            elif n==127: n=struct.unpack('>Q',self.rfile.read(8))[0]
            if not h[1]&128: note('ws: a frame without a mask'); break
            mask=self.rfile.read(4); d=bytes(c^mask[i%4] for i,c in enumerate(self.rfile.read(n))); op=h[0]&15
            if op==8: send(8,d); break
            if op==9: send(10,d); continue
            if op in (0,1):
                text+=d
                if h[0]&128:
                    a=answer(json.loads(text),'ws'); text=b''
                    if a: send(1,json.dumps(a).encode())
        note('ws closed')
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

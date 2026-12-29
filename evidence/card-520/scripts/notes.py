# notes.py PORT: an MCP server over HTTP; while the file "down" is there it answers 502.
import json,os,sys,http.server
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def do_GET(self): self.send_error(405)
    def do_DELETE(self): self.send_response(200); self.end_headers()
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if os.path.exists('down'): self.send_error(502); return
        if 'id' not in r: self.send_response(202); self.end_headers(); return
        res={'initialize':{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"notes","version":"1"}},'tools/list':{"tools":[{"name":"read","description":"Read the notes","inputSchema":{"type":"object"}}]},'tools/call':{"content":[{"type":"text","text":"Buy milk."}]}}.get(r['method'])
        o={"jsonrpc":"2.0","id":r['id']}; o.update({"result":res} if res else {"error":{"code":-32601,"message":"no"}})
        b=json.dumps(o).encode(); self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

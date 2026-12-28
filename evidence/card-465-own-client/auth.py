# auth.py PORT: an MCP server behind a sign-in that knows one client: id "me", secret "opensesame", redirect http://localhost:8123/callback.
import base64,json,sys,urllib.parse as u
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
P=int(sys.argv[1]); B="http://127.0.0.1:%d"%P; R="http://localhost:8123/callback"
class H(BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,code,o,**h):
        b=json.dumps(o).encode(); self.send_response(code); self.send_header("Content-Type","application/json"); self.send_header("Content-Length",str(len(b)))
        for k,v in h.items(): self.send_header(k,v)
        self.end_headers(); self.wfile.write(b)
    def do_GET(self):
        p=u.urlparse(self.path); q=dict(u.parse_qsl(p.query))
        if p.path=="/.well-known/oauth-authorization-server": return self.out(200,{"authorization_endpoint":B+"/authorize","token_endpoint":B+"/token","token_endpoint_auth_methods_supported":["client_secret_basic"]})
        if p.path=="/authorize":
            if q.get("client_id")!="me" or q.get("redirect_uri")!=R: return self.out(400,{"error":"this redirect address is not registered: "+q.get("redirect_uri","")})
            return self.out(302,{},Location=R+"?code=c&state="+u.quote(q["state"]))
        self.out(404,{})
    def do_POST(self):
        b=self.rfile.read(int(self.headers["Content-Length"])); a=self.headers.get("Authorization","")
        if self.path=="/token":
            ok=a=="Basic "+base64.b64encode(b"me:opensesame").decode()
            return self.out(200,{"access_token":"t1","expires_in":3600}) if ok else self.out(401,{"error":"invalid_client"})
        if a!="Bearer t1": return self.out(401,{"error":"sign in"})
        r=json.loads(b)
        if "id" not in r: return self.out(202,{})
        x={"initialize":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"own","version":"1"}},"tools/list":{"tools":[{"name":"look","inputSchema":{"type":"object"}}]}}.get(r["method"])
        self.out(200,{"jsonrpc":"2.0","id":r["id"],"result":x} if x else {"jsonrpc":"2.0","id":r["id"],"error":{"code":-32601,"message":"no"}})
ThreadingHTTPServer(("127.0.0.1",P),H).serve_forever()

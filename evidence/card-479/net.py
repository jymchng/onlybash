# net.py PORT MODE [CERT KEY]: answers everything with a page: html200, html403, html502; with CERT over TLS
import sys,http.server,ssl
P,M=int(sys.argv[1]),sys.argv[2]
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def any(self):
        n=int(self.headers.get('Content-Length') or 0); self.rfile.read(n)
        b=b'<!DOCTYPE html>\n<html><head><title>Sign in to Hotel WiFi</title><style>body{color:red}</style></head><body><h1>Welcome</h1><p>Please accept the terms to go online.</p></body></html>'
        self.send_response(int(M[4:])); self.send_header('Content-Type','text/html; charset=utf-8'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    do_GET=do_POST=do_CONNECT=any
s=http.server.ThreadingHTTPServer(('127.0.0.1',P),H)
if len(sys.argv)>3:
    c=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain(sys.argv[3],sys.argv[4]); s.socket=c.wrap_socket(s.socket,server_side=True)
s.serve_forever()

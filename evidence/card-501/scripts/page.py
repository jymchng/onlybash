# page.py PORT DIR: GitHub's release page behind a proxy (CONNECT), with a certificate of its own.
# DIR/latest names the newest version (204), DIR/mode a fault: ok, cut, sum, limit, slow (0.5 MB/s), hang, signin.
import http.server, socketserver, ssl, sys, os, json, time, io
port, root = int(sys.argv[1]), sys.argv[2]
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain('srv.pem', 'srv.key')
def rd(n): return open(os.path.join(root, n)).read().strip()
class Inner(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        mode = rd('mode'); p = self.path
        open(os.path.join(root, 'page.log'), 'a').write(f"{mode} {p}\n")
        if p.endswith('/releases/latest') or '/releases?' in p or p.endswith('/releases') or '/releases/tags/' in p:
            if mode == 'limit': return self.out(403, b'{"message":"API rate limit exceeded"}')
            if mode == 'signin': return self.out(200, b'<html>Welcome to the hotel</html>')
            v = p.rsplit('v0.8.', 1)[1] if '/tags/' in p else rd('latest')
            base = f'https://github.com/jymchng/onlybash/releases/download/v0.8.{v}/'
            names = [n for n in os.listdir(os.path.join(root, 'rel', v))]
            rel = {"tag_name": f"v0.8.{v}", "body": "notes", "assets": [{"name": n, "browser_download_url": base + n} for n in names]}
            return self.out(200, json.dumps(rel if 'latest' in p or '/tags/' in p else [rel]).encode())
        f = os.path.join(root, 'rel', p.split('/v0.8.')[1].split('/')[0], p.rsplit('/', 1)[1]) if '/v0.8.' in p else ''
        if not os.path.isfile(f): return self.out(404, b'not found')
        data = open(f, 'rb').read()
        if f.endswith('.gz'):
            if mode == 'cut':
                self.send_response(200); self.send_header('Content-Length', str(len(data))); self.end_headers()
                self.wfile.write(data[:3000000]); self.wfile.flush(); self.connection.close(); return
            if mode == 'sum': data = data[:-1] + bytes([data[-1] ^ 1])
            if mode in ('slow', 'hang'):
                self.send_response(200); self.send_header('Content-Length', str(len(data))); self.end_headers()
                for i in range(0, len(data), 250000):
                    self.wfile.write(data[i:i+250000]); time.sleep(0.5 if mode == 'slow' else 3600)
                return
        self.out(200, data)
    def out(self, code, b):
        self.send_response(code); self.send_header('Content-Length', str(len(b))); self.end_headers(); self.wfile.write(b)
class Proxy(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_CONNECT(self):
        if not self.path.split(':')[0] in ('github.com', 'api.github.com'): return self.send_error(403)
        self.wfile.write(b'HTTP/1.1 200 ok\r\n\r\n'); self.wfile.flush()
        try:
            s = ctx.wrap_socket(self.connection, server_side=True); Inner(s, self.client_address, self.server); s.close()
        except (OSError, ssl.SSLError): pass
class S(socketserver.ThreadingTCPServer): allow_reuse_address = True; daemon_threads = True
S(('127.0.0.1', port), Proxy).serve_forever()

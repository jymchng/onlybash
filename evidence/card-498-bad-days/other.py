# other.py PORT KIND [HOST]: something at the address that is not OnlyBash, or a bad one
import http.server,sys,time,socket
K=sys.argv[2]
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    def go(s):
        if K=='html': b=b'<html>\n<h1>Welcome to nginx</h1></html>'; s.send_response(200)
        elif K=='404': b=b'<html>\n<h1>Not \x1b[31mfound</h1></html>'; s.send_response(404)
        elif K=='hang': time.sleep(60); return
        elif K=='401': b=b'{"error":{"code":"unauthorized","message":"bad token"}}'; s.send_response(401)
        elif K=='old': b=b'{"version":"v0.1.0"}'; s.send_response(200)
        s.send_header('Content-Length',str(len(b))); s.end_headers(); s.wfile.write(b)
    do_GET=do_POST=go
class S(http.server.ThreadingHTTPServer): address_family=socket.AF_INET6 if ':' in ''.join(sys.argv[3:]) else socket.AF_INET
S(((sys.argv[3:] or ['127.0.0.1'])[0],int(sys.argv[1])),H).serve_forever()

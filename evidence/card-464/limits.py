# limits.py PORT LOG: a stand-in for /v1/chat/completions that refuses. The last prompt picks the way: "case limited": HTTP 429 with
# Retry-After: 6 once. "case down": HTTP 503 each time from standin-1, not from another model. "case overflow": the prompt is too long until it
# was compacted. "case toolong": also after that. Each request goes to LOG.
import json,sys,time,http.server
seen={}
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,code,o,**h):
        b=json.dumps(o).encode(); self.send_response(code); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b)))
        for k,v in h.items(): self.send_header(k.replace('_','-'),v)
        self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out(200,{"object":"list","data":[{"id":"standin-1","object":"model"},{"id":"standin-2","object":"model"}]})
    def do_POST(self):
        r=json.loads(self.rfile.read(int(self.headers['Content-Length']))); all=json.dumps(r['messages']); users=[json.dumps(m['content']) for m in r['messages'] if m['role']=='user']; t=users[-1]
        way='toolong' if 'case toolong' in all or 'toolong' in seen else next((w for w in('limited','down','overflow') if 'case '+w in t),''); compacting=not r.get('tools'); n=seen[way]=seen.get(way,0)+1
        code=200
        if way=='limited' and n==1: code=429
        elif way=='down' and r['model']=='standin-1': code=503
        elif not compacting and (way=='toolong' or way=='overflow' and 'SUMMARY-OF-IT' not in all): code=400
        open(sys.argv[2],'a').write(f"{time.strftime('%H:%M:%S')} {r['model']} HTTP {code} messages={len(r['messages'])}{' (asks for a summary)' if compacting else ''} last={way or t[:40]!r}\n")
        if code==429: return self.out(429,{"error":{"message":"Rate limit reached","type":"rate_limit_error"}},Retry_After='6')
        if code==503: return self.out(503,{"error":{"message":"Service unavailable","type":"server_error"}})
        if code==400: return self.out(400,{"error":{"message":"This model's maximum context length is 8192 tokens. Your messages resulted in 9000 tokens.","type":"invalid_request_error","code":"context_length_exceeded"}})
        text="SUMMARY-OF-IT: they said hello." if compacting else f"An answer of {r['model']}. "+"It has some more words. "*8
        self.out(200,{"id":"x","object":"chat.completion","model":r['model'],"choices":[{"index":0,"message":{"role":"assistant","content":text},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}})
http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()

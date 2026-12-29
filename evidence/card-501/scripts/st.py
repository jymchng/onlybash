# st.py PORT LOG: a stand-in model (/v1/chat/completions). In the last prompt: "tool: NAME {JSON}" calls that tool,
# "drip N" answers for N seconds, anything else gets one line with the number of prompts it was sent.
import json, re, sys, time, http.server
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        b = b'{"object":"list","data":[{"id":"standin-1","object":"model"}]}'
        self.send_response(200); self.send_header('Content-Type', 'application/json'); self.send_header('Content-Length', str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_POST(self):
        r = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        def text(m):
            c = m.get('content') or ''
            return c if isinstance(c, str) else '\n'.join(p.get('text', '') for p in c)
        clean = lambda s: re.sub(r'<system-reminder>.*?</system-reminder>', '', s, flags=re.S).strip()
        ms = [m for m in r['messages'] if m['role'] != 'system']; last = ms[-1]; t = clean(text(last)); tool = last['role'] == 'tool'
        users = sum(m['role'] == 'user' for m in ms)
        open(sys.argv[2], 'a').write(f"{time.strftime('%H:%M:%S')} tool={tool} users={users} last={t[:100]!r}\n")
        ch = lambda d, f=None: self.ev({"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "choices": [{"index": 0, "delta": d, "finish_reason": f}], "usage": {"prompt_tokens": 100, "completion_tokens": 20}})
        self.send_response(200); self.send_header('Content-Type', 'text/event-stream'); self.end_headers()
        m = None if tool else re.search(r'tool: (\w+) (\{.*\})', t); d = None if tool else re.search(r'drip (\d+)', t)
        if m:
            ch({"content": "I do it.\n"}); ch({"tool_calls": [{"index": 0, "id": f"c{len(ms)}", "type": "function", "function": {"name": m[1], "arguments": m[2]}}]}); ch({}, "tool_calls")
        else:
            if d:
                for i in range(int(d[1])): ch({"content": f"Line {i+1} of {d[1]}.\n\n"}); time.sleep(1)
            ch({"content": ("The tool said: " + t[:300]) if tool else f"Answer to prompt {users}."}); ch({}, "stop")
        self.wfile.write(b"data: [DONE]\n\n"); self.wfile.flush(); self.close_connection = True
    def ev(self, o): self.wfile.write(("data: " + json.dumps(o) + "\n\n").encode()); self.wfile.flush()
http.server.ThreadingHTTPServer(('127.0.0.1', int(sys.argv[1])), H).serve_forever()

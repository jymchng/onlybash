# onlybash server, SIGTERM while PostgreSQL is away: how long until it ends.
import http.server, json, os, signal, subprocess, sys, threading, time, urllib.request
prog = sys.argv[1]; release = threading.Event(); asked = threading.Event()
class M(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self): self.send_response(200); self.end_headers(); self.wfile.write(b'{"data":[{"id":"standin-1"}]}')
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.send_response(200); self.send_header("Content-Type", "text/event-stream"); self.end_headers()
        if b"long" in body: asked.set(); release.wait(120)
        for d, f in (({"content": "the answer"}, None), ({}, "stop")):
            try: self.wfile.write(("data: " + json.dumps({"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "choices": [{"index": 0, "delta": d, "finish_reason": f}]}) + "\n\n").encode())
            except OSError: return
        try: self.wfile.write(b"data: [DONE]\n\n")
        except OSError: pass
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), M); threading.Thread(target=srv.serve_forever, daemon=True).start()
def sh(*a): return subprocess.run(a, capture_output=True, text=True).stdout.strip()
def call(port, method, path, body=None, wait=10):
    r = urllib.request.Request(f"http://127.0.0.1:{port}{path}", method=method, data=json.dumps(body).encode() if body else None, headers={"Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(r, timeout=wait))
port, bad = 18080, 0
for away in ("stop", "pause"):
    for case in ("nothing runs", "a turn waits for the model", "a turn that has ended waits to be stored", "twice SIGTERM"):
        port += 1; release.clear(); asked.clear(); sh("docker", "rm", "-f", "pg")
        sh("docker", "run", "-d", "--name", "pg", "-p", "5432:5432", "-e", "POSTGRES_PASSWORD=x", "postgres:16-alpine")
        while subprocess.run(["docker", "exec", "pg", "psql", "-h", "127.0.0.1", "-U", "postgres", "-c", "select 1"], capture_output=True, env={**os.environ, "PGPASSWORD": "x"}).returncode: time.sleep(.5)
        home = f"/tmp/h{port}"; os.makedirs(home + "/.onlybash", exist_ok=True)
        open(home + "/.onlybash/settings.json", "w").write(json.dumps({"provider": "standin", "providers": {"standin": {"api": "openai", "auth": "none", "baseUrl": f"http://127.0.0.1:{srv.server_port}/v1", "model": "standin-1"}}}))
        log = open(home + "/log", "w")
        p = subprocess.Popen([prog, "server"], stderr=log, stdout=log, cwd=home, env={"PATH": os.environ["PATH"], "HOME": home, "ONLYBASH_HOME": home + "/.onlybash", "ONLYBASH_DATA_DIR": home + "/data", "ONLYBASH_API_ADDR": f"127.0.0.1:{port}", "ONLYBASH_DB_URL": "postgres://postgres:x@127.0.0.1:5432/postgres?sslmode=disable"})
        for _ in range(100):
            try: agent = call(port, "POST", "/v1/agents", {"name": "a", "model": "standin-1"}); break
            except Exception as e: err = e; time.sleep(.2)
        else: print("no server", err, open(home + "/log").read()[-1500:]); sys.exit(1)
        if case != "nothing runs":
            call(port, "POST", f"/v1/agents/{agent['id']}/tasks", {"input": "a long one"}); assert asked.wait(20)
        time.sleep(1); sh("docker", away, "pg"); time.sleep(1)
        if "ended" in case or "twice" in case: release.set(); time.sleep(3)
        began = time.time(); p.send_signal(signal.SIGTERM)
        if "twice" in case: time.sleep(1); p.send_signal(signal.SIGTERM)
        try: p.wait(60); took = f"ended after {time.time()-began:.1f} s, code {p.returncode}"
        except subprocess.TimeoutExpired:
            p.send_signal(signal.SIGQUIT); p.wait(); took = "STILL RUNS after 60 s"; bad += 1
        else: bad += time.time() - began > 20
        print(f"| {away} | {case} | {took} |", flush=True)
        text = open(home + "/log").read()
        if "STILL" in took:
            for g in text.split("\n\n"):
                if g.startswith("goroutine") and ("server.(*Server)" in g or "patiently" in g): print("\n".join(l[:150] for l in g.split("\n")[:24] if not l.startswith("\t")))
        elif "ended" in case: print("\n".join(l[:260] for l in text.split("\n")[-7:]))
        if away == "pause": sh("docker", "unpause", "pg")
sys.exit(bad > 0)

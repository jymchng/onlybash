#!/usr/bin/env python3
"""measure.py PROGRAM[,PROGRAM…] [RUNS] [CASE…]: how long OnlyBash's starts take (card #471).

Each run is a new process in a made-up home, with a stand-in model on this machine. Several
programs take turns, so that what else the machine does falls on all of them alike. Printed for
each case: the median and the worst of the clock time, and the median CPU time of the process
that was started (not of the daemon). The terminal cases run on a pseudo-terminal of 100x30:
"frame" is when the prompt and its footer are drawn (for a
resumed conversation: its last answer), "key" when a letter typed at that moment is. For "first
answer" the key is Enter, and what is drawn the model's answer.
"""

import fcntl, json, os, pty, re, select, shutil, signal, statistics, struct, subprocess, sys, tempfile, termios, threading, time
import http.server

class Model(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def answer(self, kind, body):
        self.send_response(200); self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_GET(self):
        self.answer("application/json", b'{"object":"list","data":[{"id":"standin-1","object":"model"}]}')
    def do_POST(self):
        asked = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        said, use = {"role": "assistant", "content": "Here I am."}, {"prompt_tokens": 9, "completion_tokens": 1, "total_tokens": 10}
        if not asked.get("stream"):
            return self.answer("application/json", json.dumps({"id": "x", "object": "chat.completion", "model": "standin-1",
                "choices": [{"index": 0, "message": said, "finish_reason": "stop"}], "usage": use}).encode())
        out = b""
        for c in ({"delta": said, "finish_reason": None}, {"delta": {}, "finish_reason": "stop"}):
            out += b"data: " + json.dumps({"id": "x", "object": "chat.completion.chunk", "model": "standin-1",
                "choices": [dict(index=0, **c)], "usage": use}).encode() + b"\n\n"
        self.answer("text/event-stream", out + b"data: [DONE]\n\n")

MCP = r'''
import json, sys, time
if sys.argv[1] == "hangs": time.sleep(600)
for line in sys.stdin:
    m = json.loads(line)
    if "id" not in m: continue
    r = {}
    if m["method"] == "initialize":
        r = {"protocolVersion": m["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": sys.argv[1], "version": "1"}}
    elif m["method"] == "tools/list":
        r = {"tools": [{"name": "t%d" % i, "description": "A tool", "inputSchema": {"type": "object"}} for i in range(5)]}
    print(json.dumps({"jsonrpc": "2.0", "id": m["id"], "result": r}), flush=True)
'''

class Home:
    """A home and a project of their own."""
    def __init__(self, root, program, port, settings=None):
        self.program, self.root = program, tempfile.mkdtemp(dir=root)
        self.home, self.project = self.root + "/home", self.root + "/project"
        os.makedirs(self.home + "/.onlybash"); os.makedirs(self.project)
        with open(self.home + "/.onlybash/settings.json", "w") as f:
            json.dump({"provider": "standin", "providers": {"standin": {"api": "openai", "auth": "none",
                "baseUrl": "http://127.0.0.1:%d/v1" % port, "model": "standin-1"}}, **(settings or {})}, f)
        self.env = {"PATH": os.environ["PATH"], "TERM": "xterm-256color", "LANG": "C.UTF-8", "HOME": self.home,
                    "ONLYBASH_HOME": self.home + "/.onlybash"}
        subprocess.run(["git", "init", "-q", self.project], check=True, env=self.env)
        with open(self.project + "/main.go", "w") as f: f.write("package main\n")
    def run(self, *args, check=True):
        """The clock and CPU time of one call, and what it printed."""
        with tempfile.TemporaryFile() as out:
            began = time.perf_counter()
            p = subprocess.Popen([self.program, *args], cwd=self.project, env=self.env, stdin=subprocess.DEVNULL, stdout=out, stderr=out)
            _, status, use = os.wait4(p.pid, 0); took = time.perf_counter() - began
            p.returncode = os.waitstatus_to_exitcode(status)
            out.seek(0); text = out.read().decode()
        if check and p.returncode: raise SystemExit("%s: %s\n%s" % (args, p.returncode, text))
        return took, use.ru_utime + use.ru_stime, text
    def terminal(self, *args, trust=False, drawn="for agents", ask=False):
        """Seconds to the first frame, to the echo of the first key, and the CPU time until then."""
        began = time.perf_counter()
        pid, fd = pty.fork()
        if pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 30, 100, 0, 0))
            os.chdir(self.project); os.execve(self.program, [self.program, *args], self.env)
        seen, frame, key, cpu = b"", None, None, 0
        try:
            while time.perf_counter() - began < 60:
                if not select.select([fd], [], [], 60)[0]: break
                try: seen += os.read(fd, 65536)
                except OSError: break
                now = time.perf_counter() - began
                if b"\x1b[6n" in seen: os.write(fd, b"\x1b[1;1R"); seen = seen.replace(b"\x1b[6n", b"")
                if trust and b"trust" in seen: time.sleep(1); os.write(fd, b"\x1b[B"); time.sleep(.3); os.write(fd, b"\r"); trust, seen = False, b""
                if frame is None and not trust and drawn.encode() in seen: frame, seen = now, b""; os.write(fd, b"Z")
                elif frame is not None and key is None and b"Z" in seen:
                    key = now
                    if not ask: break
                    os.write(fd, b"\x7fhello"); time.sleep(.3); seen = b""; asked = time.perf_counter() - began; os.write(fd, b"\r")
                elif key is not None and b"Here I am." in seen: frame, key = 0, now - asked; break
            with open("/proc/%d/stat" % pid) as f:
                s = f.read().rsplit(")", 1)[1].split(); cpu = (int(s[11]) + int(s[12])) / os.sysconf("SC_CLK_TCK")
        finally:
            os.kill(pid, signal.SIGKILL); os.waitpid(pid, 0); os.close(fd)
        if key is None: raise SystemExit("no %s: %r" % ("frame" if frame is None else "key", seen[-2000:]))
        return frame, key, cpu
    def stop(self): self.run("stop")

def main():
    programs, runs, only = sys.argv[1].split(","), int((sys.argv + ["20"])[2]), sys.argv[3:]
    root = tempfile.mkdtemp(prefix="ob-start-", dir=os.environ.get("TMPDIR"))
    model = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model); model.daemon_threads = True
    threading.Thread(target=model.serve_forever, daemon=True).start()
    port, homes = model.server_address[1], []
    def new(program, settings=None):
        h = Home(root, program, port, settings); homes.append(h); h.terminal(trust=True); h.run("-p", "hi"); return h
    def many(h):
        for i in range(50):
            os.makedirs(h.project + "/d%d" % i)
            for j in range(1000): open(h.project + "/d%d/f%d.txt" % (i, j), "w").close()
        return h
    def servers(h):
        with open(root + "/mcp.py", "w") as f: f.write(MCP)
        for i in range(10):
            h.run("mcp", "add", "--scope", "user", "s%d" % i, "--", sys.executable, "-I", root + "/mcp.py", "hangs" if i == 7 else "s%d" % i)
        h.stop(); return h
    def long(h):
        """A conversation of 2,000 entries: prompts, answers with code, commands and their output."""
        h.sid = json.loads(h.run("-p", "hi", "--output-format", "json")[2])["session_id"]; h.stop()
        path = h.env["ONLYBASH_HOME"] + "/sessions/" + h.sid + "/memory/transcript.json"
        with open(path) as f: t = json.load(f)
        entries = t if isinstance(t, list) else t["entries"]
        user, said = [e for e in entries if e["role"] == "user"][0], [e for e in entries if e["role"] == "assistant"][0]
        long = []
        for i in range(500):
            call = "c%d" % i
            long.append({**user, "content": "Prompt %d: why does the test fail on Windows?" % i})
            long.append({**said, "content": "", "tool_calls": [{"id": call, "type": "function", "function": {"name": "bash", "arguments": '{"command":"ls -la d%d"}' % i}}]})
            long.append({"role": "tool", "name": "bash", "tool_call_id": call, "content": "\n".join("file-%d.go" % n for n in range(20)), "timestamp": said.get("timestamp")})
            long.append({**said, "content": "It is the **path**, see `main.go`:\n\n```go\nfunc main() {\n\tfmt.Println(%d)\n}\n```\n\n- one\n- two\n" % i})
        entries[:] = long
        with open(path, "w") as f: json.dump(t, f)
        return h
    off = lambda h, f: (h.stop(), f())[1]
    cases = {
        "version": (new, lambda h: h.run("version")[:2]),
        "print, daemon off": (new, lambda h: off(h, lambda: h.run("-p", "hi")[:2])),
        "print, daemon on": (new, lambda h: h.run("-p", "hi")[:2]),
        "terminal, daemon off": (new, lambda h: off(h, h.terminal)),
        "terminal, daemon on": (new, lambda h: h.terminal()),
        "first answer, terminal": (new, lambda h: off(h, lambda: h.terminal(ask=True)[1:])),
        "resume 2,000 entries, daemon off": (lambda p: long(new(p)), lambda h: off(h, lambda: h.terminal("--resume", h.sid, drawn="499"))),
        "resume 2,000 entries, daemon on": (lambda p: long(new(p)), lambda h: h.terminal("--resume", h.sid, drawn="499")),
        "50,000 files, terminal, daemon on": (lambda p: many(new(p)), lambda h: h.terminal()),
        "50,000 files, print, daemon on": (lambda p: many(new(p)), lambda h: h.run("-p", "hi")[:2]),
        "10 MCP servers, terminal, daemon off": (lambda p: servers(new(p)), lambda h: off(h, h.terminal)),
        "10 MCP servers, terminal, daemon on": (lambda p: servers(new(p)), lambda h: h.terminal()),
        "10 MCP servers, print, daemon off": (lambda p: servers(new(p)), lambda h: off(h, lambda: h.run("-p", "hi")[:2])),
        "10 MCP servers, print, daemon on": (lambda p: servers(new(p)), lambda h: h.run("-p", "hi")[:2]),
        "10 MCP servers, first answer, terminal": (lambda p: servers(new(p)), lambda h: off(h, lambda: h.terminal(ask=True)[1:])),
    }
    print("%d runs each; load at the start %s" % (runs, " ".join(open("/proc/loadavg").read().split()[:3])), flush=True)
    try:
        for name, (make, once) in cases.items():
            if only and not any(name.startswith(o) for o in only): continue
            hs = [make(p) for p in programs]; got = [[] for _ in hs]
            for h in hs: once(h) # the first is not counted
            for _ in range(runs):
                for h, g in zip(hs, got): g.append(once(h))
            for h, g in zip(hs, got):
                cols = list(zip(*g)); names = ["frame", "key", "CPU"] if len(cols) == 3 else ["end", "CPU"]
                print("%-40s %-22s %s" % (name, os.path.basename(h.program), "   ".join("%s %4.0f / %4.0f ms" % (n, 1000 * statistics.median(c), 1000 * max(c)) for n, c in zip(names, cols))), flush=True)
                h.stop(); shutil.rmtree(h.root); homes.remove(h)
        print("load at the end %s" % " ".join(open("/proc/loadavg").read().split()[:3]))
    finally:
        for h in homes: h.stop()
        shutil.rmtree(root, ignore_errors=True)
signal.signal(signal.SIGTERM, lambda *a: sys.exit("stopped"))
main()

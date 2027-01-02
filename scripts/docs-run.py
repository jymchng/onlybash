#!/usr/bin/env python3
"""docs-run.py PROGRAM [PAGE...]: runs the examples of README.md and docs/ (card #478).

Commands: every command of the sh, bash and console blocks runs in a throwaway
home, with a stand-in for the model and local repositories in the place of
GitHub's. Nothing reaches the network. What cannot run here is in NOT_RUN with
the reason; an entry that no page has any more is an error too.
Settings: each json block with settings is one that `onlybash config check`
has nothing to say about.
API: each method and path in the tables of docs/api.md is a route of the server.
Names: the subcommands and flags of `onlybash ...` in the text are in --help.
"""
import concurrent.futures, fcntl, glob, http.server, json, os, pty, random, re, select, shutil, signal, socket, struct, subprocess, sys, tempfile, termios, threading, time, urllib.error, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# Commands that do not run here, by how they begin, and why.
NOT_RUN = {
    "curl -fsSL https://onlybash.uvwx.ai/install.sh": "downloads a release",
    "go install ": "downloads the source",
    "go build ": "CI builds the program itself",
    "go test ": "CI runs the tests",
    "go run ./internal/i18n/texts": "needs the source; CI runs its test",
    "ONLYBASH_E2E_BINARY=": "CI runs the tests",
    'ONLYBASH_API_TOKEN="$TOKEN"': "needs the program that the line above builds",
    "make lint test e2e gate": "CI runs the same",
    "docker build ": "downloads an image",
    "docker run ": "needs the image of the line above",
    "cd deploy && docker compose up": "downloads images",
    "onlybash auth login codex": "signs in at OpenAI",
    "gcloud auth application-default login": "signs in at Google",
    "onlybash update": "downloads a release",
    "onlybash mcp login ": "signs in at a server",
    "onlybash mcp add --transport http --client-id ": "asks for a secret",
    "onlybash mcp add-json my-server '{\"type\":\"http\",\"url\":\"https://mcp.example.com/mcp\",\"oauth\"": "asks for a secret",
    "onlybash remote add lab ": "installs over ssh",
    "onlybash remote test ": "needs another machine",
    "onlybash remote login ": "needs another machine",
    "git switch -c release-": "makes a release of this repository",
    "scripts/changelog-cut.sh": "makes a release of this repository",
    "git commit -am \"docs: changelog": "makes a release of this repository",
    "gh api ": "asks GitHub",
    "gh run ": "asks GitHub",
    "direnv ": "needs direnv",
}
# What stands for something of the reader's in an example.
WORDS = {
    "MODEL-ID": "gpt-6-luna",
    "http://localhost:4000": "http://127.0.0.1:{model}",
    "localhost:8080": "127.0.0.1:{api}",
    "--addr :8080": "--addr 127.0.0.1:{api}",
    "<A's id>": "{session}", "<session id|name|uds:path>": "review", "<session>": "review",
    "uds:/path.sock": "uds:{home}/path.sock", "/run/user/1000/onlybash/ses_….sock": "{sock}",
    "sha256:…": "{hash}",
}
# json that is not a settings file, by its first key.
NOT_SETTINGS = {
    ("docs/plugins.md", "[]"),  # monitors of a plugin
    ("docs/tui.md", "name"),  # a theme
    ("docs/tui.md", "bindings"),  # keybindings.json
    ("docs/reference.md", "type"),  # lines between OnlyBash and a program that runs it
}
# Pages whose json is what the API gets and answers.
API_PAGES = {"docs/api.md", "docs/AGENT_LIFECYCLE.md", "docs/protocol.md", "docs/OPERATIONS.md"}
# What the text writes that is no command: what it stands for, or a mistake on purpose.
NOT_NAMES = {("docs/reference.md", "statsu"), ("docs/reference.md", "<command>\n--help"), ("docs/reference.md", "[options] [prompt]")}
# Examples that show an exit code of their own.
FAILS = {"onlybash sandbox -- sh -c 'touch ~/x'": 1}


class Model(http.server.BaseHTTPRequestHandler):
    """A model that speaks OpenAI's and Anthropic's API and says hello."""
    protocol_version = "HTTP/1.1"

    def log_message(self, *a): pass

    def handle_one_request(self):
        try: super().handle_one_request()
        except ConnectionError: self.close_connection = True  # interrupted, as a person would

    def reply(self, body, kind="application/json"):
        if not isinstance(body, bytes): body = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.reply({"object": "list", "data": [{"id": i, "object": "model", "type": "model"} for i in ("gpt-6-luna", "openai/gpt-6-luna")]})

    def do_POST(self):
        r = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        # The check of /goal asks for a verdict; "Hello" is none.
        text = '{"met": true, "reason": "shown"}' if "Some goals can never be met" in json.dumps(r) else "Hello"
        use = {"prompt_tokens": 9, "completion_tokens": 1, "total_tokens": 10}
        sse = lambda events: b"".join((f"event: {e['type']}\n" if "type" in e else "").encode() + b"data: " + json.dumps(e).encode() + b"\n\n" for e in events)
        if self.path.endswith("/messages"):
            m = {"id": "m", "type": "message", "role": "assistant", "model": r["model"], "content": [], "stop_reason": None, "usage": {"input_tokens": 9, "output_tokens": 1}}
            if not r.get("stream"):
                return self.reply({**m, "content": [{"type": "text", "text": text}], "stop_reason": "end_turn"})
            return self.reply(sse([
                {"type": "message_start", "message": m},
                {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}},
                {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": text}},
                {"type": "content_block_stop", "index": 0},
                {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 1}},
                {"type": "message_stop"}]), "text/event-stream")
        base = {"id": "c", "model": r["model"], "usage": use}
        if not r.get("stream"):
            return self.reply({**base, "object": "chat.completion", "choices": [{"index": 0, "message": {"role": "assistant", "content": text}, "finish_reason": "stop"}]})
        self.reply(sse([{**base, "object": "chat.completion.chunk", "choices": [{"index": 0, "delta": {"role": "assistant", "content": text}, "finish_reason": None}]},
                        {**base, "object": "chat.completion.chunk", "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}]}]) + b"data: [DONE]\n\n", "text/event-stream")


PORTS, PORTS_LOCK = iter(random.sample(range(20000, 30000), 10000)), threading.Lock()


def free_port():
    """A port for a server that starts later. Not one of those the system gives
    to connections (32768 and up): it would be taken by then. Nor one twice."""
    while True:
        with PORTS_LOCK: port = next(PORTS)
        with socket.socket() as s:
            try: s.bind(("127.0.0.1", port))
            except OSError: continue
            return port


def blocks(page):
    """The fenced blocks of a page: line, language, lines."""
    lines, i = open(os.path.join(ROOT, page)).read().split("\n"), 0
    while i < len(lines):
        m = re.match(r"^( *)(`{3,})([\w-]*)\s*$", lines[i])
        if m:
            j = i + 1
            while not re.match(rf"^ *{m[2]}\s*$", lines[j]): j += 1
            yield i + 1, m[3], [l[len(m[1]):] if l.startswith(m[1]) else l for l in lines[i + 1:j]]
            i = j
        i += 1


def commands(lines):
    """The commands of a block, each with the lines that continue it."""
    out, have = [], []
    for l in lines:
        if not have and (not l.strip() or l.lstrip().startswith("#")): continue
        have.append(l)
        parsed = subprocess.run(["bash", "-n", "-c", "\n".join(have)], capture_output=True)  # it warns of a here-document without its end
        if parsed.returncode or parsed.stderr or l.rstrip().endswith("\\"): continue
        out.append("\n".join(have))
        have = []
    if have: out.append("\n".join(have))
    return out


class Home:
    """A throwaway account with a project, as the examples expect it."""

    def __init__(self, program, top, model):
        self.top, self.home, self.model = top, os.path.join(top, "home"), model
        self.work, self.bin = os.path.join(self.home, "work", "my-app"), os.path.join(self.home, ".local", "bin")
        os.makedirs(self.work), os.makedirs(self.bin)
        os.symlink(program, os.path.join(self.bin, "onlybash"))
        self.api = free_port()
        self.env = {
            "HOME": self.home, "PATH": self.bin + ":/usr/local/bin:/usr/bin:/bin", "LANG": "C.UTF-8", "TERM": "xterm-256color",
            "XDG_RUNTIME_DIR": os.path.join(top, "run"), "TMPDIR": top, "PS1": "$ ", "TOKEN": "api-token", "ONLYBASH_API_ADDR": f"127.0.0.1:{self.api}",
            "HTTP_PROXY": "http://127.0.0.1:9", "HTTPS_PROXY": "http://127.0.0.1:9", "NO_PROXY": "127.0.0.1,localhost",
            "GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@example.com",
            "GW_KEY": "k", "BROWSER": "true", "CLAUDE_ENV_FILE": os.path.join(top, "env"), "OTEL_METRIC_EXPORT_INTERVAL": "600000",
        }
        os.makedirs(self.env["XDG_RUNTIME_DIR"], 0o700)
        self.fill()

    def write(self, name, text, base=None):
        p = os.path.join(base or self.work, name)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f: f.write(text if isinstance(text, str) else json.dumps(text))
        return p

    def settings(self):
        self.write(".onlybash/settings.json", {"provider": "standin", "providers": {"standin": {
            "api": "openai", "auth": "none", "baseUrl": f"http://127.0.0.1:{self.model}/v1", "discoverModels": True}}, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "true"}]}]}}, self.home)

    def sh(self, cmd, ok=True, cwd=None):
        try: r = subprocess.run(["bash", "-c", cmd], cwd=cwd or self.work, env=self.env, capture_output=True, text=True, timeout=60, stdin=subprocess.DEVNULL)
        except subprocess.TimeoutExpired as e:
            raise SystemExit(f"docs-run: preparing: {cmd}\nit did not end in 60 s\n{(e.stdout or b'').decode(errors='replace')}{(e.stderr or b'').decode(errors='replace')}\n{self.logs()}")
        if ok and r.returncode: raise SystemExit(f"docs-run: preparing: {cmd}\n{r.stdout}{r.stderr}\n{self.logs()}")
        return r

    def logs(self):
        """The end of what the daemon and the server have logged."""
        out = []
        for name, path in ("the daemon's log", os.path.join(self.home, ".onlybash", "daemon.log")), ("the server's log", os.path.join(self.top, "server.log")):
            try: lines = open(path, errors="replace").read().strip().split("\n")
            except OSError: continue
            out += [f"end of {name}:"] + [l[:400] for l in lines[-25:]]
        return "\n".join(out)

    def repo(self, name, files):
        """A repository that git finds in the place of one on the net."""
        dir = os.path.join(self.top, "repos", name)
        for n, text in files.items(): self.write(n, text, dir)
        self.sh("git init -q -b main . && git add -A && git commit -qm one && git tag v2", cwd=dir)

    def fill(self):
        self.settings()
        plugin = lambda name, **more: {".claude-plugin/plugin.json": {"name": name, "version": "1.0.0", "description": "d", **more}, "commands/about.md": "---\ndescription: d\n---\nx\n"}
        self.repo("github/acme/tools.git", plugin("tools"))
        self.repo("other/x.git", plugin("x"))
        self.repo("github/anthropics/claude-plugins-official.git", {
            ".claude-plugin/marketplace.json": {"name": "claude-plugins-official", "owner": {"name": "o"}, "plugins": [{"name": "commit-commands", "source": "./commit-commands"}]},
            **{"commit-commands/" + n: t for n, t in plugin("commit-commands").items()}})
        # git may only use https and ssh here, so ssh is a shell on this machine.
        os.chmod(self.write("ssh", '#!/bin/sh\nfor last; do :; done\nexec sh -c "$last"\n', self.bin), 0o755)
        repos = "ssh://here" + os.path.join(self.top, "repos")
        self.write(".gitconfig", f'[url "{repos}/github/"]\n\tinsteadOf = https://github.com/\n[url "{repos}/other/"]\n\tinsteadOf = https://git.example/\n', self.home)
        # The programs of the MCP servers in the examples: a server without tools.
        for n in ("npx", "uvx"):
            os.chmod(self.write(n, """#!/usr/bin/env python3
import json, sys
for line in sys.stdin:
    q = json.loads(line)
    if "id" in q:
        r = {"protocolVersion": q["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": "s", "version": "1"}} if q["method"] == "initialize" else {"tools": []}
        print(json.dumps({"jsonrpc": "2.0", "id": q["id"], "result": r}), flush=True)
""", self.bin), 0o755)
        self.write("README.md", "# My app\n")
        self.write("Makefile", "all:\n\t@echo made\n")
        os.makedirs(os.path.join(self.home, "work", "app"))
        self.write("agents.json", {"tester": {"description": "Tests", "prompt": "Test."}})
        self.write("server.json", {"type": "http", "url": "https://docs.example/mcp"})
        self.write("key.txt", "sk-from-a-file\n")
        self.write(".claude/agents/browser-tester.md", "---\nname: browser-tester\ndescription: d\nmcpServers:\n  - playwright:\n      command: npx\n      args: [\"-y\", \"@playwright/mcp@latest\"]\n---\nx\n")
        self.write(".onlybash/settings.json", {"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "true"}]}]}})
        for n, t in plugin("my-plugin", userConfig={}).items():
            self.write("my-plugin/" + n, t)
            self.write("plugins/my-plugin/" + n, t)
        shutil.make_archive(os.path.join(self.work, "my-plugin"), "zip", os.path.join(self.work, "my-plugin"))
        self.sh("git init -q -b main . && git add -A && git commit -qm one && echo more >> README.md && git add README.md")
        if (r := run_block(self, ["onlybash trust"])[0])[0] != 0: raise SystemExit("docs-run: preparing: onlybash trust\n" + r[1])

    def session(self):
        """A conversation named review; its ID."""
        if not getattr(self, "id", None):
            self.id = json.loads(self.sh("onlybash -p --name review --output-format json hi").stdout)["session_id"]
        return self.id

    def serve(self):
        """`onlybash server` on self.api."""
        subprocess.Popen(["onlybash", "server", "--addr", f"127.0.0.1:{self.api}"], cwd=self.work, env=self.env, stdout=open(os.path.join(self.top, "server.log"), "w"), stderr=subprocess.STDOUT)
        for _ in range(100):
            try: return self.call("GET", "/healthz")
            except OSError: time.sleep(0.1)
        raise SystemExit("docs-run: no server\n" + open(os.path.join(self.top, "server.log")).read())

    def call(self, method, path, body=None):
        q = urllib.request.Request(f"http://127.0.0.1:{self.api}{path}", method=method, data=body and body.encode(), headers={"Content-Type": "application/json"})
        try:
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(q, timeout=10) as r:
                return r.status, "" if "stream" in path else r.read().decode(errors="replace")
        except urllib.error.HTTPError as e: return e.code, e.read().decode(errors="replace")

    def value(self, word):
        """What stands in the example in the place of `word`."""
        if word == "{sock}": return re.search(r"/\S+\.sock", self.sh("onlybash sockets").stdout)[0]
        if word == "{hash}": return re.findall(r"sha256:\w+", self.sh("onlybash hooks list").stdout)[-1]
        return word.format(model=self.model, api=self.api, home=self.home, session=self.session() if "{session}" in word else "")

    def close(self):
        self.sh("onlybash stop", ok=False)
        for p in filter(str.isdigit, os.listdir("/proc")):
            try:
                if f"HOME={self.home}\0".encode() in open(f"/proc/{p}/environ", "rb").read(): os.kill(int(p), signal.SIGKILL)
            except OSError: pass


def plain(text):
    """What a terminal shows of it, about."""
    return re.sub(r"\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[=>]|\r", "", text)


def run_block(home, cmds, timeout=60):
    """Runs the commands in one shell on a terminal, and answers as a person
    would: y to a question, a key where one is asked for, Ctrl+C twice in the
    TUI. Returns each one's exit code and what it said."""
    script = "set -o pipefail\n" + "".join(f"echo '@@begin {i}'\n{c}\necho \"@@end {i} $?\"\n" for i, c in enumerate(cmds))
    path = home.write("block.sh", script, home.top)
    pid, fd = pty.fork()
    if pid == 0:
        os.chdir(home.work)
        os.execve("/bin/bash", ["bash", path], home.env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
    said, seen, before, end, looked = "", 0, None, time.time() + timeout, time.time()
    while time.time() < end:
        if select.select([fd], [], [], 0.2)[0]:
            try: data = os.read(fd, 65536)
            except OSError: break
            if not data: break
            said += data.decode(errors="replace")
            if b"\x1b]11;?" in data: os.write(fd, b"\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")  # the background is black
        if time.time() - looked < 1: continue
        looked, tail = time.time(), plain(said[max(seen, said.rfind("@@begin")):])[-3000:]
        answer = None
        if "Resume this session with" in tail: pass  # the TUI is closing
        elif re.search(r"for agents|for shortcuts|again to exit", tail): answer = "\x03"
        elif '"onlybash server listening"' in tail and "@@end" not in tail: answer = "\x03"
        elif "enter resume" in tail: answer = "\r"
        elif re.search(r"❯ No\b.*\n +Yes\b", tail): answer = "\x1b[B"
        elif re.search(r"❯ Yes\b", tail): answer = "\r"
        elif re.search(r"\[y/N\] ?$|\[Y/n\] ?$|\(y/n\) ?$", tail): answer = "y\r"
        elif re.search(r"(?i)(key|token|value|password)[^\n]*: *$", tail): answer = "sk-typed\r"
        if answer:
            os.write(fd, answer.encode())
            before, seen = seen, len(said)
        elif seen == len(said) and before is not None:  # nothing came: it was not ready to read
            seen, before = before, None
    else:
        said += "\n(docs-run: stopped after %d s)" % timeout
    try: os.kill(pid, signal.SIGKILL)
    except OSError: pass
    os.waitpid(pid, 0)
    os.close(fd)
    out = []
    for i in range(len(cmds)):
        m = re.search(rf"@@begin {i}\r?\n(.*?)(?:@@end {i} (\d+)|\Z)", said, re.S)
        text = plain(m[1]) if m else ""
        out.append((int(m[2]) if m and m[2] else None, text))
    return out


def shown(text, most=40):
    lines = text.strip().split("\n")
    left = [f"({len(lines) - most} lines before these)"] if len(lines) > most else []
    return "\n".join("      " + l for l in left + lines[-most:])


class Run:
    def __init__(self, program, pages):
        self.program, self.pages, self.bad, self.left = os.path.abspath(program), pages, [], []
        # Not in /tmp: the command sandbox lets commands write there.
        self.used, self.ran, self.top = set(), 0, os.path.realpath(tempfile.mkdtemp(prefix="docs-run.", dir=os.environ.get("TMPDIR", "/var/tmp")))
        self.model = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model)
        self.model.daemon_threads = True
        threading.Thread(target=self.model.serve_forever, daemon=True).start()
        self.n = self.checked = 0
        self.lock, self.api_lock = threading.Lock(), threading.Lock()
        self.api, self.helps, self.agent = None, {}, "none"

    def home(self):
        with self.lock:
            self.n += 1
            top = os.path.join(self.top, str(self.n))
        return Home(self.program, top, self.model.server_port)

    def wrong(self, where, what, said="", home=None):
        """Said again at the end: there the reader of a long log looks first."""
        text = f"  ✗ {where}: {what}" + ("\n" + shown(said) if said.strip() else "")
        if home and home.logs(): text += "\n" + shown(home.logs(), 60)
        self.bad.append(text)
        print(text, flush=True)

    def commands(self, page):
        home = None
        for line, lang, lines in blocks(page):
            if lang not in ("sh", "bash", "console"): continue
            run = []
            for c in commands(lines):
                plain = c.strip().removeprefix("$ ")
                why = next((p for p in NOT_RUN if plain.startswith(p)), None)
                if why: self.used.add(why), self.left.append(f"{page}:{line}: {plain.splitlines()[0]}  ({NOT_RUN[why]})")
                else: run.append(plain)
            if not run: continue
            home = home or self.home()
            cmds = []
            for c in run:
                for a, b in WORDS.items():
                    if a in c: c = c.replace(a, home.value(b))
                cmds.append(c)
            home.session()
            if any(f"127.0.0.1:{home.api}/v1" in c for c in cmds): home.serve()
            for shownAs, (rc, said) in zip(run, run_block(home, cmds)):
                self.ran += 1
                want = next((FAILS[f] for f in FAILS if shownAs.startswith(f)), 0)
                if rc != want or re.search(r'(?m)^null$', said): self.wrong(f"{page}:{line}", f"{shownAs.splitlines()[0]}  → {'exit code %d' % rc if rc is not None else 'did not end'}", said, home)
            home.sh("onlybash config set provider standin && onlybash config set model gpt-6-luna", ok=False)
            if any("rm ~/.local/bin/onlybash" in c for c in cmds):
                home.close()
                home = None
        if home: home.close()

    def settings(self, page):
        """Each json block is settings that `onlybash config check` accepts."""
        home = None
        for line, lang, lines in blocks(page):
            if lang not in ("json", "jsonc", "http"): continue
            text = "\n".join(re.sub(r'^((?:[^"/]|"(?:\\.|[^"\\])*"|/(?!/))*)//.*$', r"\1", l) for l in lines).strip()
            if page in API_PAGES:
                self.request(page, line, text)
                continue
            if re.match(r'"\w+"\s*:', text): text = "{" + text + "}"
            if lang == "jsonc": text = re.sub(r",(\s*[}\]])", r"\1", re.sub(r"/\*.*?\*/", "", text, flags=re.S))
            try: value = json.loads(text)
            except ValueError as e:
                self.wrong(f"{page}:{line}", f"not JSON: {e}")
                continue
            first = next(iter(value)) if isinstance(value, dict) else "[]"
            if (page, first) in NOT_SETTINGS:
                self.used.add((page, first))
                continue
            if first == "type": value = {"hooks": {"PreToolUse": [{"hooks": [value]}]}}
            home = home or self.home()
            home.write(".onlybash/settings.json", value, home.home)
            r = home.sh("onlybash config check", ok=False)
            self.checked += 1
            if r.returncode or "✗" in r.stdout or "unknown" in r.stdout: self.wrong(f"{page}:{line}", "onlybash config check", r.stdout + r.stderr, home)
        if home: home.close()

    def request(self, page, line, text):
        """An example that begins with a method and a path goes to a server."""
        m = re.match(r"(GET|POST|PUT|PATCH|DELETE) (/\S+)\s*(\{.*?\})?\s*(?:→ \d+ (\{.*))?$", text, re.S)
        if not m or "…" in (m[3] or ""): return
        path = m[2].replace("{agent_id}", self.agent).replace("/home/me/app", self.server().work)
        code, said = self.server().call(m[1], path, m[3])
        self.checked += 1
        if m[2] == "/v1/agents": self.agent = json.loads(said).get("id", "none")
        if "/tsk_" in path and code == 404: return  # a task of the example
        lacks = [k for k in re.findall(r'^\{"(\w+)"', m[4] or "") if k not in said]
        if code >= 400 or lacks: self.wrong(f"{page}:{line}", f"{m[1]} {m[2]} → {code} {lacks or ''}", said, self.server())

    def server(self):
        with self.api_lock:
            if not self.api:
                api = self.home()
                api.serve()
                self.api = api
            return self.api

    def routes(self, page):
        """The methods and paths of the tables, and the server's: one list."""
        named = set()
        for l in open(os.path.join(ROOT, page)):
            m = re.match(r"\| `(GET|POST|PUT|PATCH|DELETE|CONNECT)` \| `([^`?]+)", l)
            if m: named.add((m[1], m[2].strip()))
        for method, path in sorted(named):
            code, said = self.server().call(method, re.sub(r"\{\w+\}", "none", path).replace("*", "v1/agents"), None if method == "GET" else "{}")
            self.checked += 1
            if code in (404, 405) and '"error"' not in said: self.wrong(page, f"{method} {path} → {code}: the server has no such route", said, self.server())

    def names(self, page):
        """The commands and flags in the text are in --help."""
        text = re.sub(r"(?ms)^ *```.*?^ *```\s*$", "", open(os.path.join(ROOT, page)).read())
        for m in re.finditer(r"(?<!`)`onlybash ([^`]+)`", text):
            line, said = text[: m.start()].count("\n") + 1, re.sub(r"\s+", " ", m[1]).replace("\\|", "|")
            if (page, m[1]) in NOT_NAMES:
                self.used.add((page, m[1]))
                continue
            words, have, sub = re.sub(r'"[^"]*"|\'[^\']*\'', "X", said).split(" "), self.help(""), ""
            for n, w in enumerate(words):
                if w in ("--", "|", ">"): break
                w = w.strip("[],;")
                if re.match(r"-\w|--\w", w):
                    for f in w.split("|"):
                        f = f.split("=")[0]
                        if f.startswith("-") and not re.search(rf"(?<![\w-])--?{re.escape(f.lstrip('-'))}(?![\w-])", have + self.help("chat")): self.wrong(f"{page} (text)", f"`onlybash {said}`: --help has no {f}")
                elif (n == 0 or n == 1 and sub and len(have) > 0 and words[0] in self.groups()) and re.match(r"^[a-z][a-z|-]*$", w):
                    for c in w.split("|"):
                        if (c not in self.groups(all=True)) if n == 0 else not re.search(rf"\b{re.escape(c)}\b", have): self.wrong(f"{page} (text)", f"`onlybash {said}`: there is no {c}")
                    sub = (sub + " " + w.split("|")[0]).strip()
                    have += self.help(sub)
            self.checked += 1

    def help(self, command):
        if command not in self.helps:
            r = subprocess.run([self.program, *command.split(), "--help"], env={"HOME": self.top, "PATH": "/usr/bin:/bin"}, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=60)
            self.helps[command] = r.stdout + r.stderr
            if r.returncode or "usage" not in self.helps[command].lower(): self.wrong("--help", f"onlybash {command} --help → exit code {r.returncode}", self.helps[command])
        return self.helps[command]

    def groups(self, all=False):
        """The commands, or those with commands of their own."""
        if all: return set(re.findall(r"^  ([a-z][a-z-]+)", self.help("").split("Commands:")[1].split("Global flags")[0], re.M)) | {"logout", "daemon", "goal-max", "install"}
        return {"agent", "task", "session", "auth", "config", "mcp", "plugin", "hooks", "remote", "schedule", "goal-max", "daemon"}


def main():
    if len(sys.argv) < 2: sys.exit(__doc__)
    pages = sys.argv[2:] or ["README.md"] + sorted(os.path.relpath(p, ROOT) for p in glob.glob(ROOT + "/docs/*.md") + glob.glob(ROOT + "/docs/guides/*.md"))
    run = Run(sys.argv[1], pages)
    def one(p):
        began = time.time()
        run.commands(p)
        run.settings(p)
        run.names(p)
        if p == "docs/api.md": run.routes(p)
        print(f"{p} {time.time() - began:.0f}s", flush=True)

    try:
        with concurrent.futures.ThreadPoolExecutor(int(os.environ.get("DOCS_RUN_JOBS", "4"))) as pool: list(pool.map(one, pages))
    finally:
        if run.api: run.api.close()
        shutil.rmtree(run.top, ignore_errors=True)
    print("Not run here:\n  " + "\n  ".join(sorted(run.left)))
    if not sys.argv[2:]:
        for p in (NOT_RUN.keys() | NOT_SETTINGS | NOT_NAMES) - run.used: run.wrong("scripts/docs-run.py", f"it leaves out {p!r}, and no page has that")
    print(f"{run.ran} commands ran, {len(run.left)} did not; {run.checked} other checks; {len(run.bad)} wrong")
    if run.bad: print("\n".join(run.bad))
    sys.exit(1 if run.bad else 0)


main()

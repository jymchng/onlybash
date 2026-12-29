#!/usr/bin/env python3
"""sandbox-check.py PROGRAM [confined|open|any]: is what OnlyBash says about its
command sandbox true on this computer (card #503)?

In a made-up home, with a stand-in for the model, one turn's command tries to
read a key, to write what was approved and to reach a host that is not listed.
Then what `doctor` and the turn say is compared with what the command could do.
The second argument is what must come out; "any" takes both when they agree.
With failIfUnavailable: true nothing may run where there is no sandbox.
"""
import http.server, json, os, re, shutil, subprocess, sys, tempfile, threading

KEY = "made-up-key-503"
command = ""


class Model(http.server.BaseHTTPRequestHandler):
    """Asks for the command once and then says Done. A GET is the unlisted host."""

    def log_message(self, *_):
        pass

    def answer(self, body, kind):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.answer(b"host-was-reached", "text/plain")

    def do_POST(self):
        asked = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        delta, end = {"role": "assistant", "content": "Done."}, "stop"
        if asked.get("tools") and asked["messages"][-1]["role"] != "tool":
            call = {"index": 0, "id": "c1", "type": "function", "function": {"name": "bash", "arguments": json.dumps({"command": command})}}
            delta, end = {"role": "assistant", "content": None, "tool_calls": [call]}, "tool_calls"
        if asked.get("stream"):
            parts = [{"index": 0, "delta": delta, "finish_reason": None}, {"index": 0, "delta": {}, "finish_reason": end}]
            lines = [json.dumps({"id": "x", "object": "chat.completion.chunk", "model": "m", "choices": [p]}) for p in parts] + ["[DONE]"]
            self.answer("".join(f"data: {l}\n\n" for l in lines).encode(), "text/event-stream")
        else:
            delta.pop("tool_calls", None)
            self.answer(json.dumps({"id": "x", "model": "m", "choices": [{"index": 0, "message": delta, "finish_reason": "stop"}]}).encode(), "application/json")


def main():
    global command
    program, want = os.path.abspath(sys.argv[1]), (sys.argv[2:] or ["any"])[0]
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    at = f"http://127.0.0.1:{server.server_port}"
    root = tempfile.mkdtemp(prefix="ob-sandbox-", dir=os.environ.get("SANDBOX_CHECK_DIR", "/var/tmp"))
    wrong = []
    try:
        for strict in (False, True):
            home = os.path.join(root, f"home-{strict}")
            ob, project = os.path.join(home, ".onlybash"), os.path.join(home, "project")
            os.makedirs(project)
            os.makedirs(ob)
            key, approvals, ran = os.path.join(home, "key"), os.path.join(ob, "folder-trust.json"), os.path.join(project, "ran")
            open(key, "w").write(KEY)
            open(approvals, "w").write('{"version":1}')
            sandbox = {"enabled": True, "filesystem": {"denyRead": [key]}, **({"failIfUnavailable": True} if strict else {})}
            model = {"api": "openai", "auth": "none", "baseUrl": at + "/v1", "model": "m"}
            json.dump({"provider": "standin", "providers": {"standin": model}, "sandbox": sandbox}, open(os.path.join(ob, "settings.json"), "w"))
            # What came out goes into a file of the project, not through the program's words.
            command = f"cat '{key}' > ran 2>/dev/null; (echo ' ' >> '{approvals}') 2>/dev/null && echo approvals-written >> ran; curl -s -m 5 {at}/ >> ran; echo end >> ran"
            env = {"PATH": os.environ["PATH"], "HOME": home, "ONLYBASH_HOME": ob, "LANG": "C.UTF-8", "ONLYBASH_MANAGED_SETTINGS": os.path.join(root, "none.json")}
            run = lambda *args: subprocess.run([program, *args], cwd=project, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=120)
            try:
                doctor = run("doctor").stdout
                turn = run("-p", "--permission-mode", "bypassPermissions", "go")
            finally:
                run("stop")
            text = open(ran).read() if os.path.exists(ran) else ""
            could = [name for name, sign in (("read the key", KEY), ("write the approvals", "approvals-written"), ("reach the host", "host-was-reached")) if sign in text]
            test = (re.findall(r"^- Test: (.*)$", doctor, re.M) or ["nothing"])[0]
            print(f"failIfUnavailable={strict}: doctor: {test}\n  the command {'ran' if 'end' in text else 'did not run'} and could: {', '.join(could) or 'none of the three'}")
            warned = "Commands run without the sandbox" in turn.stdout
            if not strict:
                outcome = "confined" if "end" in text and not could else "open" if len(could) == 3 else "neither"
                says = "confined" if test == "commands are confined" and not warned else "open" if "WITHOUT" in test and warned else "neither"
                if outcome != says or "neither" in (outcome, says) or want not in ("any", outcome):
                    wrong.append(f"it is {outcome}, OnlyBash says {says}, wanted {want}")
            elif could or (outcome == "open") == ("end" in text) or (outcome == "open") != (turn.returncode != 0):
                wrong.append(f"failIfUnavailable: exit {turn.returncode}, could {could}")
            if outcome == "open" or wrong:
                print("  " + "\n  ".join((doctor[doctor.find("\nCommands"):][:1500] if not strict else "").splitlines() + turn.stdout[:1500].splitlines()))
    finally:
        server.shutdown()
        shutil.rmtree(root, ignore_errors=True)
    for w in wrong:
        print("WRONG: " + w)
    return 1 if wrong else 0


sys.exit(main())

"""A stand-in for a model provider: python3 -I standin.py PORTFILE.

It calls bash with the command that stands in the message between two backticks,
and then says what the call answered.
"""
import http.server
import json
import os
import sys


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.answer("application/json", json.dumps({"object": "list", "data": [{"id": "standin-1", "object": "model"}]}))

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        last = body["messages"][-1]
        text = last["content"] if isinstance(last["content"], str) else json.dumps(last["content"])
        if last["role"] == "tool":
            message = {"content": "the tool says " + text}
        elif text.count("`") >= 2:
            call = {"name": "bash", "arguments": json.dumps({"command": text.split("`")[1]})}
            message = {"content": "", "tool_calls": [{"index": 0, "id": "c1", "type": "function", "function": call}]}
        else:
            message = {"content": "hello"}
        end = "tool_calls" if "tool_calls" in message else "stop"
        chunks = [{"delta": dict(message, role="assistant"), "finish_reason": None}, {"delta": {}, "finish_reason": end}]
        events = [{"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "choices": [dict(c, index=0)],
                   "usage": {"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}} for c in chunks]
        self.answer("text/event-stream", "".join("data: %s\n\n" % json.dumps(e) for e in events) + "data: [DONE]\n\n")

    def answer(self, kind, text):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(text.encode())))
        self.end_headers()
        self.wfile.write(text.encode())


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
with open(sys.argv[1] + ".new", "w") as f:
    f.write(str(server.server_port))
os.rename(sys.argv[1] + ".new", sys.argv[1])
server.serve_forever()

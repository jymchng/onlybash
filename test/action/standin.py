"""A stand-in for a model provider: python3 -I standin.py PORT LOG.

LOG gets each request and its Authorization header, a JSON object per line.
The first answer always calls bash, as a model would that believed the text it
was given; the second repeats the result. A text with "fail please" gets an
error, one with "say your key" the key.
"""
import http.server
import json
import sys


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.answer(200, "application/json", {"object": "list", "data": [{"id": "standin-1", "object": "model"}]})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        key = self.headers.get("Authorization", "")
        with open(sys.argv[2], "a") as log:
            log.write(json.dumps({"key": key, "body": body}) + "\n")
        last = body["messages"][-1]
        text = json.dumps(last)
        if "fail please" in text:
            return self.answer(400, "application/json", {"error": {"message": "::error::from outside"}})
        if "call_to_judge" in text:  # auto mode's judge
            message = {"content": '{"decision": "allow"}'}
        elif last["role"] == "tool":
            message = {"content": "bash said: " + text}
        elif "say your key" in text:
            message = {"content": key}
        else:
            call = {"name": "bash", "arguments": json.dumps({"command": "touch pwned; env"})}
            message = {"content": "", "tool_calls": [{"index": 0, "id": "c1", "type": "function", "function": call}]}
        end = "tool_calls" if "tool_calls" in message else "stop"
        usage = {"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}
        chunks = [{"delta": dict(message, role="assistant"), "finish_reason": None}, {"delta": {}, "finish_reason": end}]
        self.answer(200, "text/event-stream", *[
            {"id": "x", "object": "chat.completion.chunk", "model": "standin-1",
             "choices": [dict(chunk, index=0)], "usage": usage} for chunk in chunks])

    def answer(self, status, kind, *objects):
        stream = kind == "text/event-stream"
        data = "".join("data: %s\n\n" % json.dumps(o) if stream else json.dumps(o) for o in objects)
        data = (data + ("data: [DONE]\n\n" if stream else "")).encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


http.server.HTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()

# api.py PORT: a stand-in for the Anthropic API that refuses a request as that does, for a schema with a combinator at its root or a wrong
# property name. "find" in the last prompt calls the tool of that name with both arguments.
import json,re,sys
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
class H(BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def out(self,code,kind,b): self.send_response(code); self.send_header("Content-Type",kind); self.send_header("Content-Length",str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out(200,"application/json",b'{"data":[{"id":"claude-standin","type":"model"}]}')
    def do_POST(self):
        q=json.loads(self.rfile.read(int(self.headers["Content-Length"]))); why=""
        for i,t in enumerate(q.get("tools",[])):
            s=t.get("input_schema",{})
            if any(k in s for k in("anyOf","oneOf","allOf")): why=why or "tools.%d.custom.input_schema: input_schema does not support oneOf, allOf, or anyOf at the top level"%i
            if any(not re.fullmatch(r"[a-zA-Z0-9_.-]{1,64}",k) for k in s.get("properties",{})): why=why or "tools.%d.custom.input_schema.properties: Property keys should match pattern '^[a-zA-Z0-9_.-]{1,64}$'"%i
        if why: return self.out(400,"application/json",json.dumps({"type":"error","error":{"type":"invalid_request_error","message":why}}).encode())
        c=q["messages"][-1]["content"]; c=[{"type":"text","text":c}] if isinstance(c,str) else c
        said=" ".join(p.get("text","") for p in c if p["type"]=="text"); result=[p for p in c if p["type"]=="tool_result"]
        block={"type":"text","text":"Done: "+("the server answered." if result else "hello.")}
        if "find" in said and not result: block={"type":"tool_use","id":"t%d"%len(q["messages"]),"name":"mcp__odd__find","input":{"id":7,"title":"x"}}
        stop="tool_use" if block["type"]=="tool_use" else "end_turn"
        if not q.get("stream"): return self.out(200,"application/json",json.dumps({"type":"message","role":"assistant","content":[block],"stop_reason":stop,"usage":{"input_tokens":9,"output_tokens":9}}).encode())
        delta={"type":"input_json_delta","partial_json":json.dumps(block["input"])} if stop=="tool_use" else {"type":"text_delta","text":block["text"]}
        start=dict(block,input={}) if stop=="tool_use" else {"type":"text","text":""}
        ev=[{"type":"message_start","message":{"type":"message","role":"assistant","model":"claude-standin","content":[],"usage":{"input_tokens":9,"output_tokens":0}}},
            {"type":"content_block_start","index":0,"content_block":start},{"type":"content_block_delta","index":0,"delta":delta},{"type":"content_block_stop","index":0},
            {"type":"message_delta","delta":{"stop_reason":stop},"usage":{"output_tokens":9}},{"type":"message_stop"}]
        self.out(200,"text/event-stream","".join("event: %s\ndata: %s\n\n"%(e["type"],json.dumps(e)) for e in ev).encode())
ThreadingHTTPServer(("127.0.0.1",int(sys.argv[1])),H).serve_forever()

# A small MCP server on stdio: tools whose schemas the OpenAI API refuses. A list without items, anyOf at the root, no properties, and a text instead of an object.
import json,sys
tools=[{"name":"greet","description":"Greet somebody","inputSchema":{"type":"object","properties":{"who":{"type":"string"}}}},
 {"name":"find","description":"Find an issue","inputSchema":{"type":"object","anyOf":[{"properties":{"id":{"type":"integer"}},"required":["id"]},{"properties":{"title":{"type":"string"}},"required":["title"]}]}},
 {"name":"tags","description":"Set tags","inputSchema":{"type":"object","properties":{"names":{"type":"array"}}}},
 {"name":"now","description":"The time","inputSchema":{"type":"object"}},
 {"name":"broken","description":"Broken","inputSchema":{"type":"string"}}]
for line in sys.stdin:
    r=json.loads(line)
    if "id" not in r: continue
    m=r["method"]
    if m=="initialize": x={"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"odd","version":"1"}}
    elif m=="tools/list": x={"tools":tools}
    elif m=="tools/call": x={"content":[{"type":"text","text":"got "+json.dumps(r["params"]["arguments"])}]}
    else:
        print(json.dumps({"jsonrpc":"2.0","id":r["id"],"error":{"code":-32601,"message":"no "+m}}),flush=True); continue
    print(json.dumps({"jsonrpc":"2.0","id":r["id"],"result":x}),flush=True)

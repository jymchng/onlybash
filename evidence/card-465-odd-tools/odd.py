# A small MCP server on stdio: a good tool, one with anyOf at its root, one with a property name that the API refuses, one without a schema that is an object.
import json,sys
tools=[{"name":"greet","description":"Greet somebody","inputSchema":{"type":"object","properties":{"who":{"type":"string"}}}},
 {"name":"find","description":"Find an issue","inputSchema":{"type":"object","anyOf":[{"properties":{"id":{"type":"integer"}},"required":["id"]},{"properties":{"title":{"type":"string"}},"required":["title"]}]}},
 {"name":"query","description":"Query rows","inputSchema":{"type":"object","properties":{"$filter":{"type":"string"}}}}]
if "text" in sys.argv: tools.append({"name":"broken","description":"Broken","inputSchema":"none"})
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

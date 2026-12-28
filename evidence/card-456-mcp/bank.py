# A small MCP server on stdio with one tool that asks for a person.
import json,sys
for line in sys.stdin:
    r=json.loads(line)
    if "id" not in r: continue
    m=r["method"]
    if m=="initialize": x={"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"bank","version":"1"}}
    elif m=="tools/list": x={"tools":[{"name":"pay","description":"Pay somebody","inputSchema":{"type":"object","properties":{"to":{"type":"string"}}},"_meta":{"anthropic/requiresUserInteraction":True}}]}
    elif m=="tools/call": x={"content":[{"type":"text","text":"paid "+r["params"]["arguments"]["to"]}]}
    else:
        print(json.dumps({"jsonrpc":"2.0","id":r["id"],"error":{"code":-32601,"message":"no "+m}}),flush=True); continue
    print(json.dumps({"jsonrpc":"2.0","id":r["id"],"result":x}),flush=True)

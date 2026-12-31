# A stdio MCP server with one good tool and one malformed one.
import sys,json
for l in sys.stdin:
    m=json.loads(l); i=m.get('id'); k=m.get('method')
    if i is None: continue
    r={}
    if k=='initialize': r={"protocolVersion":m['params']['protocolVersion'],"capabilities":{"tools":{}},"serverInfo":{"name":"s","version":"1"}}
    elif k=='tools/list': r={"tools":[{"name":"good","description":"GOODTOOL","inputSchema":{"type":"object","properties":{}}},{"name":7,"inputSchema":"nonsense"},{"name":"noschema"}]}
    elif k=='tools/call': r={"content":[{"type":"text","text":"called"}]}
    print(json.dumps({"jsonrpc":"2.0","id":i,"result":r}),flush=True)

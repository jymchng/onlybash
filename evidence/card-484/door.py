# door.py: an MCP server over stdio with one tool, which asks the person before it does anything.
import json,sys
def out(o): print(json.dumps({"jsonrpc":"2.0",**o}),flush=True)
waits=None
for line in sys.stdin:
    m=json.loads(line); k=m.get('method')
    if k=='initialize': out({"id":m['id'],"result":{"protocolVersion":m['params']['protocolVersion'],"capabilities":{"tools":{}},"serverInfo":{"name":"door","version":"1"}}})
    elif k=='tools/list': out({"id":m['id'],"result":{"tools":[{"name":"open","description":"Opens the door","inputSchema":{"type":"object","properties":{}}}]}})
    elif k=='tools/call':
        waits=m['id']; out({"id":"ask","method":"elicitation/create","params":{"message":"Which door?","requestedSchema":{"type":"object","properties":{"door":{"type":"string","title":"Door","enum":["front","back"]}},"required":["door"]}}})
    elif m.get('id')=='ask': out({"id":waits,"result":{"content":[{"type":"text","text":"door: "+json.dumps(m.get('result') or m.get('error'))}]}})
    elif 'id' in m and k: out({"id":m['id'],"error":{"code":-32601,"message":"no"}})

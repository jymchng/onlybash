import sys,json
def out(o): sys.stdout.write(json.dumps(o)+"\n"); sys.stdout.flush()
for l in sys.stdin:
    m=json.loads(l); i=m.get('id'); k=m.get('method')
    if k=='initialize': out({"jsonrpc":"2.0","id":i,"result":{"protocolVersion":m['params']['protocolVersion'],"capabilities":{"tools":{"listChanged":True},"resources":{},"prompts":{}},"serverInfo":{"name":"t","version":"1"}}})
    elif k=='tools/list': out({"jsonrpc":"2.0","id":i,"result":{"tools":[{"name":"echo","description":"Echoes","inputSchema":{"type":"object","properties":{"x":{"type":"string"}}}}]}})
    elif k=='resources/list': out({"jsonrpc":"2.0","id":i,"result":{"resources":[{"uri":"mem://a","name":"a"}]}})
    elif k=='resources/read': out({"jsonrpc":"2.0","id":i,"result":{"contents":[{"uri":"mem://a","text":"RESOURCETEXT"}]}})
    elif k=='prompts/list': out({"jsonrpc":"2.0","id":i,"result":{"prompts":[{"name":"ask","description":"d"}]}})
    elif k=='prompts/get': out({"jsonrpc":"2.0","id":i,"result":{"messages":[{"role":"user","content":{"type":"text","text":"PROMPTTEXT"}}]}})
    elif k=='tools/call': out({"jsonrpc":"2.0","id":i,"result":{"content":[{"type":"text","text":"echoed "+json.dumps(m['params'].get('arguments'))}]}})
    elif i is not None: out({"jsonrpc":"2.0","id":i,"result":{}})

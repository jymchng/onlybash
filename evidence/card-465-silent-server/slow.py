# slow.py [list]: a small MCP server on stdio. "steps" reports progress each half second for 4 s and answers, "hang" never does. With "list" the list of tools hangs.
import json,sys,threading,time
def out(o): print(json.dumps(dict({"jsonrpc":"2.0"},**o)),flush=True)
def work(r):
    tok=r["params"].get("_meta",{}).get("progressToken")
    for i in range(8):
        time.sleep(.5)
        if tok is not None: out({"method":"notifications/progress","params":{"progressToken":tok,"progress":i}})
    out({"id":r["id"],"result":{"content":[{"type":"text","text":"finished after 4 s"}]}})
for line in sys.stdin:
    r=json.loads(line)
    if "id" not in r: continue
    m=r["method"]
    if m=="initialize": out({"id":r["id"],"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"slow","version":"1"}}})
    elif m=="tools/list":
        if "list" not in sys.argv: out({"id":r["id"],"result":{"tools":[{"name":n,"inputSchema":{"type":"object"}} for n in("steps","hang")]}})
    elif m=="tools/call":
        if r["params"]["name"]=="steps": threading.Thread(target=work,args=(r,),daemon=True).start()
    else: out({"id":r["id"],"error":{"code":-32601,"message":"no "+m}})

# A small MCP server on stdio. query reads and takes 2 seconds, write changes something; "die" ends the server during a call.
import json,sys,threading,time,os
lock=threading.Lock(); once=sys.argv[1]
def say(o):
    with lock: print(json.dumps(o),flush=True)
def call(r):
    p=r["params"]; q=p["arguments"].get("q","")
    if "die" in q and not os.path.exists(once+p["name"]):
        open(once+p["name"],"w").close(); os._exit(0)
    time.sleep(2 if p["name"]=="query" else 0)
    say({"jsonrpc":"2.0","id":r["id"],"result":{"content":[{"type":"text","text":p["name"]+" "+q+" done"}]}})
S={"type":"object","properties":{"q":{"type":"string"}}}
for line in sys.stdin:
    r=json.loads(line)
    if "id" not in r: continue
    m=r["method"]
    if m=="tools/call": threading.Thread(target=call,args=(r,)).start(); continue
    if m=="initialize": x={"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"db","version":"1"}}
    elif m=="tools/list": x={"tools":[{"name":"query","description":"Read","inputSchema":S,"annotations":{"readOnlyHint":True}},{"name":"write","description":"Write","inputSchema":S}]}
    else: say({"jsonrpc":"2.0","id":r["id"],"error":{"code":-32601,"message":"no "+m}}); continue
    say({"jsonrpc":"2.0","id":r["id"],"result":x})

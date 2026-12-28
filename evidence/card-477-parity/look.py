# look.py LOG WHAT...: what the last request had
import json,sys
r=[json.loads(l) for l in open(sys.argv[1])]
if not r: print("no request"); sys.exit()
r=r[-1]; ms=r['messages']; allt=json.dumps(ms)
for w in sys.argv[2:]:
    if w=='tools': print('tools:',' '.join(t['function']['name'] for t in r.get('tools',[])))
    elif w=='n': print('messages:',len(ms))
    elif w=='model': print('model:',r['model'],r.get('reasoning_effort'))
    elif w.startswith('sys'): print('system starts:',repr(str(ms[0]['content'])[:160]), 'len',len(str(ms[0]['content'])))
    else: print(repr(w),'in the request:',w in allt)

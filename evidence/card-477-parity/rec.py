import sys
src = open(sys.argv[0].rsplit('/',1)[0]+'/standin.py').read()
src = src.replace("ms=r['messages']; last=ms[-1]", "ms=r['messages']; last=ms[-1]; open(sys.argv[2],'a').write(json.dumps(r)+'\\n')")
src = src.replace("        elif last['role']=='tool':", """        elif last['role']=='user' and 'schema' in t and any(x['function']['name']=='structured_output' for x in r.get('tools',[])):
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"structured_output","arguments":json.dumps({"a":7})}}]
        elif last['role']=='user' and 'call: ' in t:
            n,a=t.split('call: ',1)[1].split('\\n')[0].split(' ',1)
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":n,"arguments":a}}]
        elif last['role']=='tool':""",1)
exec(compile(src, 'standin', 'exec'))

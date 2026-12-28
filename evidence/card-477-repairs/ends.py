# ends.py PORT: the stand-in model; "stop: REASON" in the prompt ends the answer with that finish_reason,
# and "helper: TEXT" starts a subagent in the background that takes 60 s.
import sys
src = open(sys.argv[0].rsplit('/',1)[0]+'/../card-477-parity/standin.py').read()
src = src.replace("        elif last['role']=='tool':", """        elif last['role']=='user' and 'big: ' in t:
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"bash","arguments":json.dumps({"command":"cat > big.txt <<'EOF'\\n"+'\\n'.join(map(str,range(40000)))+"\\nEOF\\nwc -c big.txt; tail -1 big.txt"})}}]
        elif last['role']=='user' and 'helper: ' in t:
            msg['tool_calls']=[{"index":0,"id":"c%d"%len(ms),"type":"function","function":{"name":"task","arguments":json.dumps({"agent_id":"helper","input":"run: sleep 60","description":"Look at it","isolation":"none"})}}]
        elif last['role']=='tool' and 'background' in t: msg['content']="A helper looks at it. I will tell you."
        elif last['role']=='tool':""",1)
src = src.replace("fin='tool_calls' if 'tool_calls' in msg else 'stop'", "fin='tool_calls' if 'tool_calls' in msg else t.split('stop: ',1)[1].split()[0] if 'stop: ' in t else 'stop'")
exec(compile(src, 'standin', 'exec'))

import sys
src=open(sys.argv[0].rsplit('/',1)[0]+'/standin.py').read()
src=src.replace("ms=r['messages']; last=ms[-1]","ms=r['messages']; last=ms[-1]; open(sys.argv[2],'a').write(json.dumps(r)+'\\n')")
src=src.replace("        if last['role']=='user' and 'run: ' in t:","""        def call(*c): msg['tool_calls']=[{"index":i,"id":"c%d_%d"%(len(ms),i),"type":"function","function":{"name":n,"arguments":json.dumps(a)}} for i,(n,a) in enumerate(c)]
        whole=json.dumps(ms)
        if 'sub-look' in whole and 'PARENT' not in whole:
            __import__('time').sleep(2); msg['content']='the subagent saw 7'
        elif 'PARENT late' in whole:   # agent first, then text, then the result when it answers
            if last['role']=='user' and 'PARENT late' in text(last) and 'the subagent saw' not in text(last): call(('task',{"agent_id":"Explore","input":"sub-look","description":"look"}))
            elif last['role']=='tool' and 'structured' not in t: msg['content']='I wait for it.'
            else: call(('structured_output',{"a":7}))
        elif 'PARENT early' in whole:  # the result while the agent works
            if last['role']=='user': call(('task',{"agent_id":"Explore","input":"sub-look","description":"look"}))
            else: call(('structured_output',{"a":1}))
        elif last['role']=='user' and 'view: ' in t: call(('view_image',{"path":t.split('view: ',1)[1].split()[0]}))
        elif last['role']=='user' and 'bg: ' in t: call(('bash',{"command":t.split('bg: ',1)[1].split('\\n')[0],"run_in_background":True}))
        elif last['role']=='user' and 'run: ' in t:""")
exec(compile(src,'standin','exec'))

# d.py: builds directives. from d import *
import json
def P(name,*steps): return f"NAME {name} @@"+json.dumps(list(steps))
def C(*calls,**k): return dict(calls=[{"name":n,"args":a} for n,a in calls],**k)
def Tx(t,**k): return dict(text=t,**k)
def task(name,*steps,**k): return ("task",dict(agent_id=name,description=k.pop('desc',name),input=P(name,*steps),**k))
def sh(c,**k): return ("bash",dict(command=c,**k))
def msg(to,m): return ("send_message",dict(to=to,message=m))

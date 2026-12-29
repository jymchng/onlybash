# /workflows with 60 agents: 3 hang, 2 fail, limit; stop one, stop all. $1 width
. ./env.sh; W=${1:-100}; mk w10$W; trustit
python3 -c '
from d import *
import json
ok=P("wa",C(sh("sleep 2")),Tx("w done",tok=1000)).replace("NAME wa","NAME wa#"); hang=P("wh",dict(hang=True)); 
src="""export const meta = { name: "sixty", description: "sixty agents", phases: [{ title: "Read" }] }
phase("Read")
const a = await parallel(Array.from({length: 60}, (_, i) => () => agent(i %% 20 == 3 ? %s : %s.replace("#", String(i)), { label: "p" + i })))
return a.filter(Boolean).length + " answers"
""" % (json.dumps(hang),json.dumps(ok))
print(P("main",C(("workflow",{"script":src})),Tx("workflow started")))' > $D/prompt
H=40 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; waitfor g "workflow started" 60; [ -n "$2" ] && echo "$2" > $D/st/mode; sleep 6; echo "== at work"; shot g | tail -12
key g "/workflows"; sleep 2; echo "== /workflows"; shot g | tail -40; tm send-keys -t g Enter; sleep 1.5; echo "== enter"; shot g | tail -40; sleep ${3:-15}; echo "== later"; shot g | tail -40
tm send-keys -t g Escape; sleep .5; tm send-keys -t g Escape; sleep .5; tm send-keys -t g Escape; sleep 1; key g "/usage"; sleep 2; shot g | grep -A8 "^ *Session"; tm send-keys -t g Escape; sleep 1
key g "/tasks"; sleep 1.5; echo "== /tasks"; shot g | tail -12;  tm send-keys -t g x; sleep 5; echo "== stopped"; shot g | tail -30
tm kill-session -t g; endd; python3 -I sum.py $D 300 | head -12

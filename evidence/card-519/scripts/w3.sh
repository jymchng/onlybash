# a workflow of 60 agents; $1 mode, $2 budget, $3 name
. ./env.sh; mk w3$3; trustit; echo "$1" > $D/st/mode
python3 -c '
from d import *
import json
one=P("wa",C(sh("echo hi")),Tx("w done",tok=1000)).replace("NAME wa","NAME wa#")
src="""export const meta = { name: "sixty", description: "sixty agents", phases: [{ title: "Read" }] }
phase("Read")
const a = await parallel(Array.from({length: 60}, (_, i) => () => agent(%s.replace("#", String(i)), { label: "p" + i })))
return a.filter(Boolean).length + " answers"
""" % json.dumps(one)
print(P("main",C(("workflow",{"script":src})),Tx("workflow started")))' > $D/prompt
s=$(date +%s); ob -p --permission-mode bypassPermissions --output-format json ${2:+--max-budget-usd $2} < $D/prompt > $D/out 2> $D/errout; echo "exit $? after $(($(date +%s)-s)) s"
python3 -I sum.py $D 500; head -c 2500 $D/out; echo; head -c 1500 $D/errout; endd

# budget.sh anthropic|openai: a budget of $0.40 with subagents, and with a workflow, that would go on for longer. Beside it the bill.
. "$(dirname "$0")/env.sh"; A=$1; export EX=""
python3 -I - > $T/steps.json <<'P'
import json
step = {"calls": [["bash", {"command": "echo x"}]], "out": 1500, "sleep": .2}
many = lambda n: "go @@" + json.dumps([dict(step, calls=[["bash", {"command": "echo %d-%d" % (n, i)}]]) for i in range(12)])
agents = [["task", {"agent_id": "a%d" % n, "description": "a%d" % n, "input": many(n)}] for n in range(3)]
script = "export const meta={name:'w',description:'d',phases:[{title:'P'}]}\nphase('P')\nconst r=await parallel(%s.map((p,i)=>()=>agent(p,{label:'n'+i})))\nreturn r.join()" % json.dumps([many(n) for n in range(3)])
own = [step] * 12
print(json.dumps({"alone": "do @@" + json.dumps(own), "agents": "do @@" + json.dumps([{"calls": agents}] + own), "workflow": "do @@" + json.dumps([{"calls": [["workflow", {"script": script}]]}] + own)}))
P
one() { # NAME SETTINGS FLAGS
 mk b-$A-$1 $A "$2"; ob trust </dev/null >/dev/null 2>&1
 python3 -Ic 'import json,sys; print(json.load(open(sys.argv[1]))[sys.argv[2]])' $T/steps.json ${1%-*} > $D/prompt
 ob -p --output-format json --permission-mode bypassPermissions $3 "$(cat $D/prompt)" </dev/null > $D/out.json 2> $D/err.txt; sleep 2
 echo "== $1 ($3$2)"; python3 -Ic 'import json,sys
rows=[json.loads(l) for l in open(sys.argv[1]+"/st/bill")]; usd=sum(r["usd"] for r in rows); o=json.load(open(sys.argv[1]+"/out.json"))
print("bill $%.4f, over $0.40 by $%.4f; the dearest request $%.4f, %d requests; json says $%s, %s: %s" % (usd, usd-.4, max(r["usd"] for r in rows), len(rows), o.get("total_cost_usd"), o.get("subtype"), str(o.get("result"))[:200]))' $D
 endd; }
for k in alone agents workflow; do one $k-flag '' '--max-budget-usd 0.4'; one $k-setting ',"defaultSessionBudgetUsd":0.4' ''; done

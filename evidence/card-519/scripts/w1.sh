# 20 subagents at once, five of them with two each; $1: mode for the stand-in while they work; $2 budget
. ./env.sh; mk w1$3; trustit; echo "$1" > $D/st/mode
python3 -c '
from d import *
subs=[task(f"a{i}",C(sh(f"echo {i} > f{i}.txt; sleep 1")),*( [C(task(f"a{i}n1",Tx("n1 done",sleep=2,tok=1000)),task(f"a{i}n2",Tx("n2 done",sleep=2,tok=1000))),Tx("waiting")] if i%4==0 else []),Tx(f"done {i}",tok=1000)) for i in range(20)]
print(P("main",C(*subs),Tx("all started",tok=100)))' > $D/prompt
s=$(date +%s); ob -p --permission-mode bypassPermissions --output-format json ${2:+--max-budget-usd $2} < $D/prompt > $D/out 2> $D/errout; echo "exit $? after $(($(date +%s)-s)) s"
python3 -I sum.py $D; head -c 1500 $D/out; echo; head -c 1500 $D/errout; git -C $D/repo worktree list | head -30; git -C $D/repo status --short | head; endd

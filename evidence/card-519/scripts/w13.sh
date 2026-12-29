# a finished subagent is written to again: its row, its answer
. ./env.sh; W=${1:-100}; mk w13; trustit
python3 -c '
from d import *
print(P("main",C(task("one",Tx("one done",tok=1000),desc="read one"),task("two",C(sh("sleep 25")),Tx("two done"),desc="read two")),Tx("started")))' > $D/prompt
python3 -c '
from d import *
print(P("main2",C(msg("one",P("again",C(sh("sleep 9"),tok=1000),Tx("again done")))),Tx("written")))' > $D/prompt2
H=40 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; sleep 10; key g "$(cat $D/prompt2)"; sleep 5; echo "== at work again"; shot g | tail -22; key g "/tasks"; sleep 1; shot g | tail -8; tm send-keys -t g Escape; sleep 9; echo "== done"; shot g | tail -24
tm kill-session -t g; endd

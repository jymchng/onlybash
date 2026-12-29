# the terminal with 12 agents, 3 of them waiting for nested ones; $1 width, $2 what happens: esc | kill | limit | none
. ./env.sh; W=$1; mk w5$W$2; trustit
python3 -c '
from d import *
subs=[task(f"a{i}",C(sh(f"echo {i} > f{i}.txt; sleep {4+i}")),*([C(task(f"a{i}n",C(sh("sleep 25")),Tx("nested done",tok=1000),desc=f"check part {i}"))] if i<3 else []),*[C(sh("sleep 6"),tok=1000) for _ in range(3)],Tx(f"done {i}"),desc=f"read part {i}") for i in range(12)]
print(P("main",C(*subs),Tx("Twelve agents are at work.")))' > $D/prompt
H=44 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; waitfor g "at work" 60; sleep 4; echo "== started"; shot g
case $2 in limit) echo "limit 4 10" > $D/st/mode;; esac
sleep 12; echo "== later"; shot g | tail -26
case $2 in
 esc) tm send-keys -t g Escape; sleep 1; tm send-keys -t g Escape; sleep 2; echo "== esc"; shot g | tail -22;;
 kill) kill9; sleep 8; echo "== daemon killed"; shot g | tail -40;;
 limit) sleep 12;  echo "== limited"; shot g | tail -26;;
esac
key g "/tasks"; sleep 2; echo "== /tasks"; shot g | tail -40; tm send-keys -t g Escape; sleep 1
[ -n "$MORE" ] && . ./$MORE
tm kill-session -t g; endd

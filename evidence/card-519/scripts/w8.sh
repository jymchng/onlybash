# a team: three tasks (3 waits for 1), two teammates that both claim task 1, one fails, messages between them and to an idle one; a plugin monitor beside it
. ./env.sh; W=${1:-100}; SET=',"env":{"ONLYBASH_EXPERIMENTAL_AGENT_TEAMS":"1"}'; mk w8$W; trustit
python3 -c '
from d import *
T=lambda s,**k:("task_create",dict(subject=s,**k)); U=lambda i,s:("task_update",dict(task_id=i,status=s))
def mate(n,*st): a=task("worker",*st,desc=n+" works"); a[1]["name"]=n; return a
print(P("main",C(T("parser")),C(T("tests")),C(T("docs",blocked_by=["1"])),
 C(mate("ann",C(U("1","in_progress")),C(sh("sleep 9")),C(U("1","completed"),msg("bob","parser is done")),Tx("ann is done")),
   mate("bob",C(sh("sleep 2")),C(U("1","in_progress")),C(U("2","in_progress")),C(U("3","in_progress")),C(sh("sleep 14")),Tx("bob stops without finishing"))),Tx("The team works.")))' > $D/prompt
H=44 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; waitfor g "The team works" 60; sleep 7; echo "== working"; shot g | tail -24
sleep 8; echo "== ann idle"; shot g | tail -28; sleep 10;  echo "== both idle"; shot g | tail -30
tm kill-session -t g; endd; python3 -I sum.py $D 300

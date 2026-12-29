# messages: to a running agent, two at the same moment, to one that just ended (two at once), to oneself, same names, one that is waiting for its own agent
. ./env.sh; mk w2; trustit
python3 -c '
from d import *
print(P("main",
 C(task("runner",C(sh("sleep 3")),C(sh("sleep 3")),Tx("runner done")),task("one",Tx("one done"),desc="early"),task("two",Tx("two done"),desc="twin"),task("three",C(sh("sleep 6")),Tx("three done"),desc="twin"),
   task("boss",C(task("slow",Tx("slow done",sleep=14))),Tx("boss waits"),desc="boss"),
   task("s1",C(sh("sleep 2")),C(msg("parent","s1 to parent"),msg("runner","s1 to runner"),msg("early","s1 to early")),Tx("s1 done")),
   task("s2",C(sh("sleep 2")),C(msg("parent","s2 to parent"),msg("runner","s2 to runner"),msg("early","s2 to early")),Tx("s2 done"))),
 C(sh("sleep 4")),
 C(msg("runner","A for runner"),msg("runner","B for runner"),msg("early","hello early"),msg("twin","hello twin"),msg("main","to myself"),msg("nobody","x"),msg("boss","hello boss"),("send_message",{})),
 Tx("all sent")))' > $D/prompt
ob -p --permission-mode bypassPermissions --output-format json $X < $D/prompt > $D/out 2> $D/errout; echo "exit $?"
python3 -I sum.py $D 900; echo; python3 -I - $D <<'P'
import json,sys
for l in open(sys.argv[1]+'/st/log'):
    l=json.loads(l)
    if l['name']!='main': print(l['t'],l['name'],l['code'],l.get('gone',''),repr(l['last'][:330]))
P
head -c 1500 $D/errout; endd

# the conversation is closed / sent to the background / compacted while its agents work. $1 what
. ./env.sh; W=100; mk w12$1; trustit
python3 -c '
from d import *
print(P("main",C(*[task(f"a{i}",*[C(sh("sleep 5")) for _ in range(4)],Tx(f"done {i}")) for i in range(3)]),Tx("started")))' > $D/prompt
H=40 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; sleep 10
case $1 in exit) key g "/exit"; sleep 3; echo "== /exit"; shot g | tail -14;  tm send-keys -t g Enter; sleep 3; echo "== enter"; shot g | tail -8; sleep 4;;
 bg) key g "/background"; sleep 4; echo "== /background"; shot g | tail -14; sleep 22;;
 compact) key g "/compact"; sleep 6; echo "== /compact"; shot g | tail -26; sleep 18; shot g | tail -26;;
esac
[ "$1" = compact ] || { H=40 open h $W --permission-mode bypassPermissions --continue; sleep 8; echo "== --continue"; shot h | tail -34; key h "and now"; sleep 5; shot h | tail -22; tm kill-session -t h; }
tm kill-session -t g; endd; python3 -I - $D/st/log <<'P'
import json,sys
for l in open(sys.argv[1]):
    d=json.loads(l); print(d['t'],d['name'],d.get('gone',''),d['last'][:90].replace('\n',' '))
P

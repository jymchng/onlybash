# /goal: provider down and back; the terminal killed; the conversation opened again
. /tmp/walk/tm.sh; W=${W:-100}
echo down > $T/mode; rm -f $T/met; mk goal$W; putb; ob trust </dev/null >/dev/null 2>&1; : > $T/st.log
EX="ONLYBASH_MAX_RETRY_WAIT_MS=2000"; open g $W onlybash --permission-mode bypassPermissions; sleep 4; trust g
key g "/goal the file is there"; sleep 11; echo "== provider down"; shot g | grep -v "^ *$" | tail -10
echo ok > $T/mode; sleep 28; echo "== it is back, nobody typed"; shot g | grep -v "^ *$" | tail -12
p=$(tm list-panes -t g -F '#{pane_pid}'); c=$(pgrep -P $p -x onlybash | head -1); [ -n "$c" ] && tr '\0' '\n' < /proc/$c/environ | grep -qx "ONLYBASH_HOME=$D/ob" && kill -9 $c; tm kill-session -t g; sleep 6
echo "== terminal killed; status"; ob status </dev/null | sed -n '/^now/,$p'
open g $W onlybash --permission-mode bypassPermissions --continue; sleep 9; echo "== opened again"; shot g | grep -v "^ *$" | tail -8
echo 1 > $T/met; key g "go on"; sleep 6; echo "== a message, goal met"; shot g | grep -v "^ *$" | tail -8
rm -f $T/met; tm kill-session -t g; endd; rm -rf $D

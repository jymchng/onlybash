. /tmp/walk/tm.sh
# background agent, nested message, background command; $1: kill | 529 | stop
echo ok > $T/mode; mk bg1; putb; ob trust </dev/null >/dev/null 2>&1
EX="ONLYBASH_MAX_RETRY_WAIT_MS=2000"
open g 100 onlybash --permission-mode bypassPermissions; sleep 4; trust g; : > st.log
key g 'tool: bash {"command":"sleep 300","run_in_background":true}'; sleep 4
key g 'tool: task {"description":"count","agent_id":"general","input":"drip 15 x","run_in_background":true}'; sleep 5
shot g | tail -22; ob status </dev/null | tail -4
case $1 in kill) kill9;; stop) ob stop </dev/null;; *) echo $1 > $T/mode; sleep 1;; esac
sleep 13; echo "== after $1"; shot g | tail -26; echo ok > $T/mode; : > st.log
key g "drip 1 go on"; sleep 7; echo "== next prompt"; shot g | tail -26; cat st.log | cut -c1-300
python3 -Ic "
import json,sys,glob
for f in glob.glob(sys.argv[1]):
  d=json.load(open(f))
  for e in (d if isinstance(d,list) else d.get('entries',[]))[-4:]: print(str(e.get('role')),str(e.get('content'))[:700],'\n--')" "$D/ob/sessions/*/memory/transcript.json"
tm kill-session -t g; endd; ps -eo pid,args | grep "[s]leep 300$"

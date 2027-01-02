[[ "${D:-}" == /*/?* ]] || { echo "steps for bench.sh, not to be run alone" >&2; exit 2; } # without D every process would match below
dm(){ (cd $D/there/proj; $Y $BIN daemon "$@" 2>&1); }
kill $B; Y="${Y% ONLYBASH_API_TOKEN=*}"; dm ensure >/dev/null
trap 'dm stop >/dev/null; kill $S 2>/dev/null; sleep 1; p=$(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); [ -z "$p" ] || { echo "left: $p"; kill $p; }' EXIT
api(){ curl -s --unix-socket $D/there/.onlybash/daemon/api.sock -H 'Content-Type: application/json' -H "Authorization: Bearer $(cat $D/there/.onlybash/daemon/control.key 2>/dev/null)" "$@"; }
id(){ python3 -c 'import json,sys; print(json.load(sys.stdin)["'$1'"])'; }
A=$(api -X POST -d '{"name":"x","model":"standin-1","provider":"standin"}' http://o/v1/agents | id id)
K=$(api -X POST -d '{"input":"run: sleep 5","execution":{"mode":"autonomous","permission_mode":"bypassPermissions"}}' http://o/v1/agents/$A/tasks | id task_id); sleep 2
SID=$(api http://o/v1/tasks/$K | id session_id)
m(){ api -w ' %{http_code}\n' -X POST -d '{"id":"'$1'","text":"look at the logs"}' "http://o/v1/sessions/$SID/messages?from_agent=true&task_id=$K"; }
echo "to the running turn: $(m msg_1)"; for i in $(seq 40); do api http://o/v1/tasks/$K | grep -q COMPLETED && break; sleep 1; done
api http://o/v1/tasks/$K | grep -o '"state":"[A-Z]*"'
echo "again: $(m msg_1)"
dm stop | head -1; dm ensure | sed "s,http.*,restarted,"
echo "again after a restart: $(m msg_1)"; echo "another one: $(m msg_2)"

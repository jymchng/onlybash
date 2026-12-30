# pictures and files; HB may be an older program
python3 - $D/home/.onlybash/settings.json http://127.0.0.1:$Q $D/there/proj $TOK <<'P'
import json,sys
p=sys.argv[1]; d=json.load(open(p)); d['remoteHosts']={'gpu':{'url':sys.argv[2],'token':sys.argv[4],'allowSpawn':True,'defaultProjectDir':sys.argv[3]}}; json.dump(d,open(p,'w'))
P
open --permission-mode bypassPermissions; sleep 4; t capture-pane -p -t a | grep -q "Yes, I accept\|1\. No" && { t send-keys -t a Down; sleep .5; t send-keys -t a Enter; }; wait_for "for agents"; sleep 1
s "tool: spawn_session {\"prompt\":\"begin\",\"host\":\"gpu\",\"name\":\"demo\",\"notify\":true}"; sleep 12
ID=$(api http://127.0.0.1:$Q/v1/sessions | python3 -c 'import json,sys; x=json.load(sys.stdin)["sessions"][0]; print(x["session_id"], x["agent_id"])'); set -- $ID; echo "$ID"
for i in $(seq ${TURNS:-60}); do api -o /dev/null -X POST -d '{"input":"turn '$i' of its own","session_id":"'$1'"}' http://127.0.0.1:$Q/v1/agents/$2/tasks; sleep .25; done
sleep 10; see "${PRE}04-turns-without-end"
[ -n "$PRE" ] || { wait_for "goes on by itself" 400; sleep 6; see "05-put-together"; }
echo "rows: $(t capture-pane -S - -p -t a | grep -c 'Session "demo"')"

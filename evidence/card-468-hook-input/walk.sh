# What hooks hear: each input is kept in $D/heard, one line for each event
HERE=/data/workspace/wt/card-468/evidence/card-468-hook-input # the worktree
kill $S; python3 -I $HERE/standin-hooks.py $P & S=$!
cp $HERE/bank.py $D/proj/
printf '#!/bin/sh\n{ cat; echo; } >> %s/heard\n' $D > $D/hear.sh; chmod +x $D/hear.sh
H="[{\"hooks\":[{\"type\":\"command\",\"command\":\"$D/hear.sh\"}]}]"
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"default"},"mcpServers":{"bank":{"command":"python3","args":["-I","bank.py"],"toolLoading":"eager"}},
 "hooks":{"PermissionRequest":$H,"PostToolUse":$H,"PostToolUseFailure":$H,"Stop":$H}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; h=$($X $BIN hooks approve --user </dev/null 2>&1 | grep -oE "sha256:[0-9a-f]+" | tail -1); $X $BIN hooks approve --user --hash "$h" 2>&1 | tail -1
sleep 2; t send-keys "/rename payments" Enter; sleep 2
t send-keys "pay acme" Enter; sleep 5; see "MCP call"
t send-keys Enter; sleep 4
t send-keys "run: ls nowhere" Enter; sleep 5
t send-keys "later: sleep 40" Enter; sleep 5; t send-keys Enter; sleep 5; see "at the end a command still runs"
python3 -I - $D/heard <<'E' | sed "s#$D#DIR#g" > $D/h.txt
import json,sys
for l in open(sys.argv[1]):
    if not l.strip(): continue
    d=json.loads(l)
    print(json.dumps({k:d[k] for k in ('hook_event_name','session_title','tool_name','mcp_server','permission_suggestions','is_interrupt','background_tasks','session_crons') if k in d},ensure_ascii=False))
E
cat $D/h.txt; [ -z "${SHOTS:-}" ] || cp $D/h.txt $SHOTS/03-heard.txt

# a server that sends nothing: a call in the background, with -p, and a list of tools that never comes. EV: this folder
kill $S; sed "s/^        if last\['role'\]=='user' and 'run: ' in t:/        if last['role']=='user' and t.startswith('call '): msg['tool_calls']=[{'index':0,'id':'c%d'%len(ms),'type':'function','function':{'name':'mcp__slow__'+t.split()[1],'arguments':'{}'}}]\n        elif last['role']=='user' and 'run: ' in t:/" /data/workspace/wt/standin.py > $D/model.py; python3 -I $D/model.py $P & S=$!
cp $EV/slow.py $D/proj
conf(){ cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "env":{"ONLYBASH_MCP_TOOL_IDLE_TIMEOUT":"3000","ONLYBASH_MCP_AUTO_BACKGROUND_MS":"1500"},"permissions":{"allow":["mcp__slow"]},
 "mcpServers":{"slow":{"command":"python3","args":["-I","slow.py"],"toolLoading":"eager"}$1}}
J
}
conf ""
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 2
t send-keys "call steps" Enter; sleep 8; see "progress for 4 s"
t send-keys "call hang" Enter; sleep 6; see "nothing for 3 s"
(cd $D/proj; time $X $BIN -p "call hang" 2>&1) > $D/p.txt 2>&1; cat $D/p.txt; [ -z "${SHOTS:-}" ] || grep -v '^user\|^sys\|^$' $D/p.txt > $SHOTS/03-print.txt
conf ',"broken":{"command":"python3","args":["-I","slow.py","list"]},"short":{"command":"python3","args":["-I","slow.py"],"timeout":500}'
[ -n "${NOLIST:-}" ] || { (cd $D/proj; time $X $BIN mcp list 2>&1) > $D/p.txt 2>&1; cat $D/p.txt; grep -v '^user\|^sys\|^$' $D/p.txt > $SHOTS/04-mcp-list.txt; }

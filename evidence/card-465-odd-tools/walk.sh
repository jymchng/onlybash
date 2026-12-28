# odd tools of an MCP server and an API that refuses their schemas. EV: this folder
kill $S; python3 -I $EV/api.py $P & S=$!; cp $EV/odd.py $D/proj
conf(){ cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"anthropic","auth":"none","baseUrl":"http://127.0.0.1:$P","model":"claude-standin"}},
 "permissions":{"allow":["mcp__odd"]},"mcpServers":{"odd":{"command":"python3","args":["-I","odd.py"$1],"toolLoading":"eager"}}}
J
}
conf ""
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 2
t send-keys "hello" Enter; sleep 5; see "hello"
t send-keys "find it" Enter; sleep 5; see "find"
t send-keys "/mcp" Enter; sleep 3; see "mcp"
t send-keys Enter; sleep 1; see "the server"
t send-keys Escape; sleep 1; t send-keys Escape; sleep 1
conf ', "text"'
(cd $D/proj; $X $BIN mcp list 2>&1) > $D/p.txt; cat $D/p.txt; [ -z "${SHOTS:-}" ] || cp $D/p.txt $SHOTS/05-mcp-list-with-a-broken-tool.txt

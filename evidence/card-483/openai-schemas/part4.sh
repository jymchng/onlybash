cp $EV/odd.py $D/proj
conf <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://localhost.:$P/v1","model":"standin-1"}},
 "permissions":{"allow":["mcp__odd"]},"mcpServers":{"odd":{"command":"python3","args":["-I","odd.py"],"toolLoading":"eager"}}}
J
serve strict; start
say "hello"; sleep 5; see 01-hello
say 'call: mcp__odd__find {"id":7,"title":"x"}'; sleep 5; see 02-the-tool-with-anyOf
say 'call: mcp__odd__tags {"names":["a"]}'; sleep 5; see 03-the-list-without-items
say "/mcp"; sleep 3; see 04-mcp; t send-keys Enter; sleep 1; see 05-the-server

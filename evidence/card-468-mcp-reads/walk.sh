# MCP reads in one answer, a write between them, and a server that ends during a call
HERE=/data/workspace/wt/card-468/evidence/card-468-mcp-reads # the worktree
kill $S; python3 -I $HERE/standin-db.py $P & S=$!
cp $HERE/db.py $D/proj/
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"default","allow":["mcp__db"]},"mcpServers":{"db":{"command":"python3","args":["-I","db.py","$D/once-"],"toolLoading":"eager"}}}
J
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "for shortcuts"; sleep 2
t send-keys "db: query=a query=b query=c write=d query=e" Enter; sleep 9; see "three reads at once, then a write, then a read"
t send-keys "db: query=die" Enter; sleep 9; see "the server ended during a read"
t send-keys "db: write=die" Enter; sleep 6; see "the server ended during a write"

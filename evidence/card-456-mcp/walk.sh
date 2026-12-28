# an MCP tool that asks for a person at every call: bypass mode and an allow rule, then -p
kill $S; python3 -I standin-pay.py $P & S=$!
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"bypassPermissions","allow":["mcp__bank__pay"]},"skipDangerousModePermissionPrompt":true,
 "mcpServers":{"bank":{"command":"python3","args":["-I","bank.py"],"toolLoading":"eager"}}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 2
t send-keys "pay acme" Enter; sleep 5; see "asked in bypass mode"
t send-keys Enter; sleep 3; see "after yes"
t send-keys "pay acme" Enter; sleep 4; see "asked again"
t send-keys Escape; sleep 2; see "after no"
(cd $D/proj; $X $BIN -p "pay acme" 2>&1) > $D/p.txt; cat $D/p.txt; [ -z "${SHOTS:-}" ] || cp $D/p.txt $SHOTS/05-print.txt

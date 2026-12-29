# What card #520 had read in tests only, once in the built program.
mkdir -p "$D/project/.claude/skills/count"; printf -- '---\nname: count\ndescription: Counts the files\ncontext: fork\nbackground: false\n---\nCount the files of this project.\n' > "$D/project/.claude/skills/count/SKILL.md"
printf '{"enableHooks":true,"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"/no/such/program"},{"type":"command","command":"sleep 30","timeout":1}]}]}}\n' > "$D/managed.json"
W=100; open; say "hello"; cap hook-missed; P=1 say "/exit"
run hook-missed -p "hello" --output-format stream-json --verbose
printf '{}\n' > "$D/managed.json"; endd
W=100; open; P=3 say "use the skill"; cap fork-waits; sleep 9; cap fork-done; say "/skill-doctor"; cap skill-doctor; P=1 say "/exit"
W=60; open; say "/skill-doctor"; cap skill-doctor; P=1 say "/exit"
run fork -p "use the skill" --output-format stream-json --verbose
run budget -p "spend it all" --max-budget-usd 3 --output-format json
run budget-text -p "spend it all" --max-budget-usd 3
"$B" mcp add --scope user --transport sse oldsse http://127.0.0.1:18530/sse > "$OUT/walk/add.txt" 2>&1
"$B" mcp add-json --scope user socket '{"type":"ws","url":"ws://127.0.0.1:18530/ws"}' >> "$OUT/walk/add.txt" 2>&1
run mcp-sse -p "notes over oldsse"; run mcp-ws -p "notes over socket"; run mcp-list mcp list
W=100; open; say "/mcp"; cap mcp; key Escape; P=1 say "/exit"; endd
clean < "$D/mcp.log" > "$OUT/walk/server.txt"

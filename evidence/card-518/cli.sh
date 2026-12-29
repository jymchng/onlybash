#!/bin/bash
BIN=${BIN:-onlybash}; D=/tmp/ob-518; P=18518; L=$D/req.jsonl
rm -rf $D; mkdir -p $D/home/.onlybash $D/p/.claude/skills/greet $D/p/.claude/rules $D/p/sub $D/other; cd $D/p; git init -q
python3 -I model.py $P $L & M=$!; sleep 1
S='"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:'$P'/v1","model":"standin-1"}}'
set_(){ echo "{$S$1}" > $D/home/.onlybash/settings.json; }; set_
echo '{}' > $D/managed.json
O="env -i PATH=$PATH TERM=dumb LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash ONLYBASH_MANAGED_SETTINGS=$D/managed.json timeout 60 $BIN"
trap 'env HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash $BIN stop >/dev/null 2>&1; kill $M' EXIT
n(){ echo; echo "#### $*"; }
sys(){ tail -1 $L | python3 -Ic 'import json,sys,re; r=json.loads(sys.stdin.read()); t="\n".join(m["content"] if isinstance(m["content"],str) else json.dumps(m["content"]) for m in r["messages"]); import os; [print(k, k in t) for k in sys.argv[1:]]' "$@"; }
tools(){ tail -1 $L | python3 -Ic 'import json,sys; print([t["function"]["name"] for t in json.loads(sys.stdin.read()).get("tools",[])])'; }
printf '# Proj\nMAINWORD\n@extra.md\n' > CLAUDE.md; echo IMPORTWORD > extra.md
printf -- '---\npaths: "sub/*.go"\n---\nPATHWORD\n' > .claude/rules/go.md; echo 'package x' > sub/a.go
printf -- '---\nname: greet\ndescription: greets\n---\nGREET all=[$ARGUMENTS] first=[$0] second=[$ARGUMENTS[1]] id=[ID$1]\n' > .claude/skills/greet/SKILL.md
printf 'APPENDWORD' > $D/app.txt
n version; $O --version
n "-p text"; $O -p "alpha"; sys MAINWORD IMPORTWORD PATHWORD
n "-c"; $O -c -p "beta"; sys alpha beta
n "json session id"; $O -p x --output-format json --session-id 11111111-2222-4333-8444-555555555555 | cut -c1-400
n "-r from other folder"; (cd $D/other; $O -r 11111111-2222-4333-8444-555555555555 -p gamma 2>&1 | tail -3)
n "append file"; $O -p x --append-system-prompt-file $D/app.txt >/dev/null; sys APPENDWORD
n "dead rule"; $O -p x --allowedTools 'Bsh(ls)' 2>&1 | head -4
n "unknown mode"; $O -p x --permission-mode foo 2>&1 | head -3; echo "exit $?"
n "unknown effort"; $O -p x --effort foo 2>&1 | head -3
n "setting-sources"; $O -p x --setting-sources foo 2>&1 | head -3
n "json-schema"; $O -p 'calls: [["StructuredOutput",{"a":1}]]' --json-schema '{"type":"object","properties":{"a":{"type":"integer"}},"required":["a"]}' --output-format json 2>&1 | cut -c1-500; tools
n "max-turns"; $O -p 'run: ls' --max-turns 1 --output-format json 2>&1 | cut -c1-300; echo "exit ${PIPESTATUS[0]}"
n "disable slash"; $O -p '/greet a b' --disable-slash-commands 2>&1 | tail -3
n "skill args"; $O -p '/greet one two' >/dev/null 2>&1; tail -1 $L | grep -o 'GREET[^"\\]*'
n "rule with paths"; $O -p 'run: cat sub/a.go' --dangerously-skip-permissions 2>&1 | tail -2; sys PATHWORD
n "debug-file"; $O -p x --debug-file $D/dbg.txt >/dev/null 2>&1; wc -l < $D/dbg.txt
n "partial"; $O -p x --output-format stream-json --include-partial-messages --verbose 2>&1 | grep -o '"type":"[a-z_]*"' | sort | uniq -c
n "mcp add/list/get/remove"; $O mcp add foo -- /nonexistent/prog 2>&1 | tail -2; $O mcp list 2>&1 | tail -3; $O mcp get foo 2>&1 | head -8; $O mcp remove foo 2>&1 | tail -1
n "mcp get hides"; $O mcp add --transport http bar https://127.0.0.1:9/mcp --header 'Authorization: Bearer SECRETX' 2>&1 | tail -1; $O mcp get bar 2>&1 | grep -c SECRETX; $O mcp remove bar >/dev/null 2>&1
n "agents json"; $O agents --json 2>&1 | head -c 400
n "purge dry"; $O purge --dry-run 2>&1 | head -6
n "auto-mode"; $O auto-mode defaults 2>&1 | head -4
n "plugin dir"; mkdir -p $D/pl/.claude-plugin $D/pl/commands; echo '{"name":"pp"}' > $D/pl/.claude-plugin/plugin.json; echo 'PLUGWORD $ARGUMENTS' > $D/pl/commands/hey.md; $O --plugin-dir $D/pl -p '/pp:hey z' >/dev/null 2>&1; tail -1 $L | grep -o 'PLUGWORD[^"\\]*'
n "claudeMdExcludes"; set_ ',"claudeMdExcludes":["**/p/CLAUDE.md"]'; $O -p x >/dev/null 2>&1; sys MAINWORD
n "availableModels"; set_ ',"availableModels":["other"]'; $O -p x 2>&1 | head -3; $O -p x --model standin-1 2>&1 | head -3
n "hooks"; set_ ',"enableHooks":true'; echo '{"enableHooks":true,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo NOPE >&2; exit 2"}]}],"PostToolBatch":[{"hooks":[{"type":"command","command":"echo batch >> /tmp/ob-518/h"}]}],"SessionEnd":[{"hooks":[{"type":"command","command":"echo end >> /tmp/ob-518/h"}]}],"UserPromptSubmit":[{"hooks":[{"type":"command","command":"cat > /tmp/ob-518/ups; echo HOOKCTX"}]}]}}' > $D/managed.json; $O -p 'run: echo hi' --dangerously-skip-permissions 2>&1 | tail -2; sys HOOKCTX NOPE; cat $D/h; cat $D/ups | cut -c1-400; echo '{}' > $D/managed.json; set_
n "sandbox excluded"; set_ ',"sandbox":{"enabled":true,"excludedCommands":["docker *"]}'; $O -p 'x' 2>&1 | head -5; $O config check 2>&1 | head -8
n "prompt after question"; set_
n "cache var"; env -i PATH=$PATH HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash DISABLE_PROMPT_CACHING=1 $BIN -p x 2>&1 | head -3
n "find prune delete"; mkdir -p $D/p/keep; touch $D/p/keep/k; $O -p 'run: find . -name keep -prune -o -name k -delete' --dangerously-skip-permissions 2>&1 | tail -2; ls keep
n "logs"; $O logs 2>&1 | tail -2 | cut -c1-200

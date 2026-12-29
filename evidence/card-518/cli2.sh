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
sys(){ tail -1 $L | python3 -Ic 'import json,sys,re; r=json.loads(sys.stdin.read()); t="\n".join(m["content"] if isinstance(m.get("content"),str) else json.dumps(m.get("content")) for m in r["messages"]); import os; [print(k, k in t) for k in sys.argv[1:]]' "$@"; }
tools(){ tail -1 $L | python3 -Ic 'import json,sys; print([t["function"]["name"] for t in json.loads(sys.stdin.read()).get("tools",[])])'; }
printf '# Proj\nMAINWORD\n@extra.md\n' > CLAUDE.md; echo IMPORTWORD > extra.md
printf -- '---\npaths: "sub/*.go"\n---\nPATHWORD\n' > .claude/rules/go.md; echo 'package x' > sub/a.go
printf -- '---\nname: greet\ndescription: greets\n---\nGREET all=[$ARGUMENTS] first=[$0] second=[$ARGUMENTS[1]] id=[ID$1]\n' > .claude/skills/greet/SKILL.md
printf 'APPENDWORD' > $D/app.txt

n "json-schema"; $O -p 'calls: [["structured_output",{"a":1}]]' --json-schema '{"type":"object","properties":{"a":{"type":"integer"}},"required":["a"]}' --output-format json 2>&1 | grep -o '"structured_output":[^}]*}'
n "purge dry"; $O -p x >/dev/null; $O purge $D/p --dry-run 2>&1 | head -6
n "hook context"; echo '{"enableHooks":true,"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"echo HOOKCTX"}]}]}}' > $D/managed.json; $O -p x >/dev/null 2>&1; sys HOOKCTX; echo '{}' > $D/managed.json
n "exclude dynamic"; $O -p x --exclude-dynamic-system-prompt-sections >/dev/null 2>&1; tail -1 $L | python3 -Ic 'import json,sys; r=json.loads(sys.stdin.read()); print([(m["role"],"MAINWORD" in str(m.get("content"))) for m in r["messages"]])'
n "safe-mode"; $O -p x --safe-mode >/dev/null 2>&1; sys MAINWORD
n "no persistence"; $O -p x --no-session-persistence --session-id 11111111-2222-4333-8444-555555555556 >/dev/null 2>&1; $O -r 11111111-2222-4333-8444-555555555556 -p y 2>&1 | tail -2
n "deniedModels"; echo '{"deniedModels":["standin-1"]}' > $D/managed.json; $O -p x 2>&1 | tail -3; echo '{}' > $D/managed.json
n "respawn"; $O respawn --help 2>&1 | head -3; $O respawn --all 2>&1 | tail -2
n "import"; mkdir -p $D/home/.claude/commands; echo hi > $D/home/.claude/commands/mine.md; $O import --help 2>&1 | head -4
n "ID1"; $O -p '/greet one two' >/dev/null 2>&1; tail -1 $L | grep -o 'GREET[^"\\]*'

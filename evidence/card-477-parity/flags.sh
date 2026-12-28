# With tm.sh; HERE is this folder.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I $HERE/rec.py $P $D/requests & S=$!; sleep 1; cd $D/proj; T=$HERE
git add -A; git -c user.name=a -c user.email=a@example.invalid commit -qm one
o(){ echo "== $*"; : > $D/requests; $X $BIN "$@" </dev/null 2>&1 | cut -c1-400; }
l(){ python3 -I $T/look.py $D/requests "$@"; }
mkdir -p $D/other .claude/skills/greet .claude/rules .claude/commands; echo SYSFILE > $D/sys; echo APPFILE > $D/app
printf -- '---\nname: greet\ndescription: Greets people\nwhen_to_use: WHENTOUSE\narguments: [who, how]\nmodel: standin-1\neffort: low\n---\nGreet $ARGUMENTS / $0 / $ARGUMENTS[1] / $who / ${CLAUDE_SKILL_DIR} / ${CLAUDE_SESSION_ID} / ${CLAUDE_EFFORT} / ${CLAUDE_PROJECT_DIR} END\n' > .claude/skills/greet/SKILL.md
echo 'RULEALWAYS' > .claude/rules/a.md; printf -- '---\npaths: ["**/*.go"]\n---\nRULEGO\n' > .claude/rules/go.md
echo 'MAIN @imported.md' > CLAUDE.md; echo IMPORTED > imported.md
o -p hi; l sys tools RULEALWAYS RULEGO IMPORTED 'Greets people' WHENTOUSE
o -p "/greet Ann warmly"; l 'Greet Ann warmly / Ann / warmly / Ann / ' model; python3 -I -c "
import json;r=json.loads(open('$D/requests').readlines()[-1]);import re;print(re.search('Greet Ann.{0,400}',json.dumps(r['messages'])).group(0)[:420])"
o -p --append-system-prompt APPTEXT --append-system-prompt-file $D/app hi; l APPTEXT APPFILE
o -p --system-prompt SYSTEXT --system-prompt-file $D/sys hi; l sys
o -p --system-prompt " " hi; l sys
o -p --bare hi; l sys tools RULEALWAYS IMPORTED 'Greets people'
o -p --disable-slash-commands "/greet Ann"; l 'Greet Ann' 'Greets people'
o -p --max-turns 1 "run: echo a"; 
o -p --json-schema '{"type":"object","properties":{"a":{"type":"integer"}},"required":["a"]}' --output-format json schema
o -p --allowedTools "Bash(touch *)" --permission-mode dontAsk "run: touch z"; ls z
o -p --disallowedTools "Bash(touch *)" --permission-mode bypassPermissions "run: touch y"; ls y
o -p --disallowedTools WebSearch hi; l tools
o -p --tools "" hi; l tools
o -p --add-dir $D/other --permission-mode acceptEdits "run: touch $D/other/q"; ls $D/other
o --version
o -p --name Named --output-format json hi | tail -1 | cut -c1-80
o -p -r Named second; l n
o -p -c --fork-session third; l n
o -p --session-id 11111111-2222-4333-8444-555555555555 hi; o -p -r 11111111-2222-4333-8444-555555555555 again; l n
o -p --no-session-persistence GONE; o agents --json --all | grep -c GONE
o -p --mcp-config '{"mcpServers":{"x":{"command":"false"}}}' --strict-mcp-config --output-format stream-json --verbose hi | grep -o '"mcp_servers":[^]]*]'
o -p --debug-file $D/dbg.log hi; wc -l < $D/dbg.log
o -p --permission-prompt-tool mcp__x__y --permission-mode manual "run: touch w"
o -p --fallback-model other hi

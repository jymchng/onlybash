# With tm.sh; HERE is this folder.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I $HERE/rec.py $P $D/requests & S=$!; sleep 1; cd $D/proj; T=$HERE
git add -A; git -c user.name=a -c user.email=a@example.invalid commit -qm one; echo '// more' >> main.go
o(){ echo "== $*"; : > $D/requests; $X $E $BIN "$@" </dev/null 2>&1 | cut -c1-${W:-260}; }
l(){ python3 -I $T/look.py $D/requests "$@"; }
set1(){ $X $BIN config set "$1" "$2" 2>&1 | cut -c1-200; }
B="--permission-mode bypassPermissions"
for c in /simplify /security-review /run /verify "/update-config theme" "/loop 5m hi" /goal; do o -p $B "$c"; python3 -I -c "
import json
r=[json.loads(l) for l in open('$D/requests')]
if r:
  c=r[0]['messages'][-1]['content']; c=c if isinstance(c,str) else ' '.join(p.get('text','') for p in c); print('  sent:',repr(c[:150]), len(c))"; done
set1 bashOutputMaxChars 100; W=420 o -p $B "run: seq 200"; W=420 o -p $B "run: seq 200; false"; set1 bashOutputMaxChars ""
E="BASH_MAX_OUTPUT_LENGTH=60" W=420 o -p $B "run: seq 100"
E="BASH_DEFAULT_TIMEOUT_MS=1500 BASH_MAX_TIMEOUT_MS=2000" W=420 o -p $B "run: sleep 4; echo late"
E="ANTHROPIC_MODEL=other-1" o -p hi; l model
E="CLAUDE_CODE_SUBAGENT_EFFORT=low" o -p $B 'call: task {"agent_id":"helper","input":"do it","description":"d","isolation":"none"}'; python3 -I -c "
import json
for l in open('$D/requests'): r=json.loads(l); print('  ',r.get('reasoning_effort'), len(r['messages']), repr(str(r['messages'][-1]['content'])[:80]))"
o -p --session-id 11111111-2222-4333-8444-555555555555 --output-format json hi | grep -o '"session_id":"[^"]*"'
o -p --settings '{"claudeMd":"FROMSET","language":"French"}' hi; l FROMSET French
mkdir -p $D/home/.claude; echo 'USERMD' > $D/home/.claude/CLAUDE.md; echo LOCALMD > CLAUDE.local.md; o -p hi; l USERMD LOCALMD
$X $BIN daemon --help | head -3; $X $BIN logs | tail -1 | cut -c1-100
printf '{"type":"user","message":{"role":"user","content":"one"}}\n{"type":"user","message":{"role":"user","content":[{"type":"text","text":"two"}]}}\n' | $X $BIN -p --input-format stream-json --output-format stream-json --verbose 2>&1 | cut -c1-110 | grep -v '"init"'
o -p $B --disable-slash-commands '/simplify'
$X $BIN -p --max-budget-usd 0 hi 2>&1 | head -3

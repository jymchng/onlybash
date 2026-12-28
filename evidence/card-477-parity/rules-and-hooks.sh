# With tm.sh; HERE is this folder.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I $HERE/rec.py $P $D/requests & S=$!; sleep 1; cd $D/proj; T=$HERE
git add -A; git -c user.name=a -c user.email=a@example.invalid commit -qm one
o(){ echo "== $*"; : > $D/requests; $X $BIN "$@" </dev/null 2>&1 | cut -c1-${W:-300}; }
l(){ python3 -I $T/look.py $D/requests "$@"; }
set1(){ $X $BIN config set "$1" "$2" >/dev/null; }
mkdir -p .claude/commands sub/.claude/rules; echo 'Do the thing with $1 and $ARGUMENTS' > .claude/commands/thing.md
o -p "/thing a b"; l 'Do the thing with'
echo '-- hooks: SessionStart, UserPromptSubmit input'
cat > $D/hook.sh <<'J'
#!/bin/bash
cat >> LOGF; echo >> LOGF
case "$1" in start) echo '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"FROMSTART"}}'; [ -n "$CLAUDE_ENV_FILE" ] && echo 'export FROMHOOK=yes' >> "$CLAUDE_ENV_FILE";; esac
J
sed -i "s#LOGF#$D/hooklog#g" $D/hook.sh; chmod +x $D/hook.sh
python3 -I - $D/home/.onlybash/settings.json $D/hook.sh <<'J'
import json,sys
s=json.load(open(sys.argv[1])); h=sys.argv[2]
e=lambda a:[{"hooks":[{"type":"command","command":h+" "+a}]}]
s["hooks"]={"SessionStart":e("start"),"SessionEnd":e("end"),"Stop":e("stop")}
json.dump(s,open(sys.argv[1],"w"))
J
h=$($X $BIN hooks approve --user </dev/null 2>&1 | grep -oE "sha256:[0-9a-f]+" | tail -1); $X $BIN hooks approve --user --hash "$h" 2>&1 | tail -1
o -p "run: echo FROMHOOK=\$FROMHOOK"; l FROMSTART; sleep 1; python3 -I -c "
import json
for l in open('$D/hooklog'):
    if l.strip(): r=json.loads(l); print(r['hook_event_name'], sorted(r))"
o -p "call: ask_user_question {}"; 
set1 bashOutputMaxChars 100; W=700 o -p "run: seq 200"
set1 bashOutputMaxChars ""
set1 language French; o -p hi; python3 -I -c "import re;t=open('$D/requests').read();print(re.findall('.{30}French.{30}',t)[:1])"
set1 language ""
set1 outputStyle Concise; o -p hi; python3 -I -c "import re;t=open('$D/requests').read();print(re.findall('[Oo]utput style.{60}',t)[:1])"
set1 outputStyle ""
set1 maxOutputTokens 1234; o -p hi; grep -o '"max_[a-z_]*": [0-9]*' $D/requests; set1 maxOutputTokens ""
echo '-- env'; $X BASH_MAX_OUTPUT_LENGTH=60 $BIN -p "run: seq 100" </dev/null | cut -c1-500
$X BASH_DEFAULT_TIMEOUT_MS=1500 BASH_MAX_TIMEOUT_MS=2000 $BIN -p "run: sleep 4; echo late" </dev/null | cut -c1-400
echo '-- permissions'; python3 -I - $D/home/.onlybash/settings.json <<'J'
import json,sys
s=json.load(open(sys.argv[1])); s.pop("hooks"); s["permissions"]={"allow":["Bash(touch *)","WebFetch(domain:example.com)"],"ask":["Bash(touch askme)","Bash(ls secret*)"],"deny":["Bash(touch denied)","Read(./.env)","Read(!./.env.example)"]}
json.dump(s,open(sys.argv[1],"w"))
J
echo S=1 > .env; echo E=1 > .env.example
W=260
for c in "touch ok1" "touch askme" "touch denied" "cat .env" "cat .env.example" "ls secret"; do for m in dontAsk bypassPermissions; do o -p --permission-mode $m "run: $c"; done; done
o -p --permission-mode plan "run: touch planned"; o -p --permission-mode plan "run: ls"
echo "-- agents"; mkdir -p .claude/agents; printf -- '---\nname: smith\ndescription: Works\nmaxTurns: 1\nskills: [greet]\ninitialPrompt: BEGINWITH\ncolor: red\n---\nYou are SMITH.\n' > .claude/agents/smith.md
o -p --agent smith hello; l sys BEGINWITH

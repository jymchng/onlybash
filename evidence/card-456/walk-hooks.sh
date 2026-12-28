# hooks: a refusal with exit code 1, "continue": false, one more instruction at the end
cat > $D/pre.sh <<'S'
#!/bin/sh
in=$(cat)
case "$in" in
*secrets*) echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"secrets.txt is not for agents"}}'; exit 1;;
*budget*) echo '{"continue":false,"stopReason":"The budget of this hour is used up."}';;
esac
S
cat > $D/stop.sh <<'S'
#!/bin/sh
in=$(cat); f=$(dirname "$0")/told
case "$in" in *"You said: finish"*) [ -e "$f" ] || { : > "$f"; echo '{"hookSpecificOutput":{"hookEventName":"Stop","additionalContext":"Run the tests before you stop."}}'; };; esac
S
chmod +x $D/*.sh; echo top > secrets.txt
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"allow":["Bash(cat *)","Bash(echo *)"]},
 "hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"$D/pre.sh"}]}],"Stop":[{"hooks":[{"type":"command","command":"$D/stop.sh"}]}]}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; h=$($X $BIN hooks approve --user </dev/null 2>&1 | grep -oE "sha256:[0-9a-f]+" | tail -1); $X $BIN hooks approve --user --hash "$h" 2>&1 | tail -3
t send-keys "run: cat secrets.txt" Enter; sleep 5; see "exit code 1 with a refusal"
t send-keys "run: echo budget" Enter; sleep 5; see "continue false"
t send-keys "finish" Enter; sleep 6; see "one more instruction at the end"

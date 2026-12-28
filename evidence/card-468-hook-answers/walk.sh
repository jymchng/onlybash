# PermissionRequest hooks that change the call and the permissions; a UserPromptSubmit hook that names the conversation
cat > $D/perm.sh <<'H'
#!/bin/sh
in=$(cat)
say(){ echo '{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow",'"$1"'}}}'; }
case "$in" in
*"touch a"*) say '"updatedInput":{"command":"touch b"}';;
*mkdir*) say '"updatedPermissions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"mkdir *"}],"behavior":"allow","destination":"session"},{"type":"addRules","rules":[{"toolName":"Bash"}],"behavior":"allow","destination":"projectSettings"},{"type":"setMode","mode":"bypassPermissions","destination":"session"}]';;
esac
H
printf '#!/bin/sh\necho "{\\"hookSpecificOutput\\":{\\"hookEventName\\":\\"UserPromptSubmit\\",\\"sessionTitle\\":\\"payments\\"}}"\n' > $D/title.sh; chmod +x $D/*.sh
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"default"},
 "hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"$D/perm.sh"}]}],"UserPromptSubmit":[{"hooks":[{"type":"command","command":"$D/title.sh"}]}]}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; h=$($X $BIN hooks approve --user </dev/null 2>&1 | grep -oE "sha256:[0-9a-f]+" | tail -1); $X $BIN hooks approve --user --hash "$h" 2>&1 | tail -1
t send-keys "run: touch a" Enter; sleep 5; see "the hook changed the call"
t send-keys "/clear" Enter; sleep 3
t send-keys "run: mkdir one" Enter; sleep 5; see "the hook changed the permissions"
t send-keys "run: chmod 700 one" Enter; sleep 5; see "other commands ask as before"

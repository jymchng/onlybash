# a PreToolUse hook that puts a call off: -p, --resume without an answer, with one, and the same hook in the terminal
cat > $D/pre.sh <<'H'
#!/bin/sh
in=$(cat); a=$(dirname "$0")/answer
case "$in" in *deploy*) if [ -e "$a" ]; then echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","updatedInput":{"command":"echo deploy to '"$(cat "$a")"'"}}}'; else echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"defer"}}'; fi;; esac
H
chmod +x $D/pre.sh
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"default"},"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"$D/pre.sh"}]}]}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; h=$($X $BIN hooks approve --user </dev/null 2>&1 | grep -oE "sha256:[0-9a-f]+" | tail -1); $X $BIN hooks approve --user --hash "$h" 2>&1 | tail -1
p(){ echo "\$ onlybash -p --output-format json $*"; (cd $D/proj; $X $BIN -p --output-format json "$@" < /dev/null > $D/out 2>&1; echo "exit $?" > $D/code)
  python3 -I -c 'import json,sys
for l in open(sys.argv[1]):
    try: d=json.loads(l)
    except ValueError: print(l.strip()); continue
    print(json.dumps({k:d.get(k) for k in ("subtype","result","stop_reason","terminal_reason","deferred_tool_use","permission_denials")}))
    open(sys.argv[2],"w").write(d["session_id"])' $D/out $D/id; cat $D/code; }
{ p "run: echo deploy"; id=$(cat $D/id); p --resume $id; echo staging > $D/answer; p --resume $id; p --resume $id; } | sed "s#$D#DIR#g; s/ses_[a-z0-9]*/SESSION/g" > $D/p.txt
cat $D/p.txt; [ -z "${SHOTS:-}" ] || { mkdir -p $SHOTS; cp $D/p.txt $SHOTS/00-print.txt; }
rm $D/answer; t send-keys "run: echo deploy" Enter; sleep 5; see "in the terminal"

conf <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},"permissions":{"defaultMode":"bypassPermissions"},"skipDangerousModePermissionPrompt":true,
 "hooks":{"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"cat >> $D/hook.json"}]}]}}
J
printf 'package shop\n\n// Price is in cents.\nfunc Price() int {\n\treturn 100\n}\n' > $D/proj/price.go; printf 'old notes\n' > $D/proj/notes.txt
H=$(cd $D/proj; $X $BIN hooks approve --user 2>&1 | grep -o "sha256:[0-9a-f]*" | tail -1); (cd $D/proj; $X $BIN hooks approve --user --hash $H) | tail -1; serve; start
say "run: sed -i s/100/120/ price.go && echo new > added.txt && rm notes.txt"; wait_for "Done."; sleep 2; see 01-a-command-that-changes-files
say "run: seq 60 > many.txt"; sleep 6; see 02-a-long-change
t send-keys C-o; sleep 2; see 03-transcript-view; t send-keys Escape
shorten < $D/hook.json > $SHOTS/04-hook-input.txt

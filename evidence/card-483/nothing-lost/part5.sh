conf <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},"permissions":{"defaultMode":"bypassPermissions"},"skipDangerousModePermissionPrompt":true}
J
serve; start
say "run: seq 60000"; sleep 6
t send-keys C-o; sleep 2; see 01-transcript-view; t send-keys Escape; sleep 1
say "/export talk.txt"; sleep 3; shorten < $D/proj/talk.txt | tail -30 > $SHOTS/02-end-of-the-export.txt
# the output of a ! command is posted to a turn, the client leaves, the turn is stopped before it reads it
say "!sleep 5; echo made by hand"; sleep 0.5; say "run: sleep 60"; sleep 9; see 03-posted-to-the-turn
say "/exit"; sleep 4; see 04-left
ID=$(basename $(ls -dt $D/home/.onlybash/sessions/ses_* | head -1)); (cd $D/proj; $X $BIN stop $ID) 2>&1 | shorten | tee $SHOTS/05-stopped.txt; sleep 3
$T kill-server; sleep 2; start -c; see 06-opened-again

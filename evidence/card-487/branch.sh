. $EV/common.sh
start --permission-mode acceptEdits
say "run: ls"; wait_for "Done."; sleep 1
say "/branch try"; wait_for "Branched conversation"; sleep 1
say "/subtask run: ls -a"; sleep 9; see 1-subtask-after-branch
say "/tasks"; sleep 2; see 2-tasks-in-the-branch; t send-keys Escape
FIRST=$($X $BIN sessions list 2>/dev/null | head -5); echo "$FIRST" | shorten

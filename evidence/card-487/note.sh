MORE=',"permissions":{"defaultMode":"auto"}'
. $EV/common.sh
start
say "run: make tidy ;; run: make tidy2"; sleep 8; see 1-the-note
t send-keys C-x; sleep 0.3; t send-keys d; sleep 1; see 2-the-one-before-it
t send-keys C-x; sleep 0.3; t send-keys d; sleep 1; see 3-gone
t send-keys "?"; sleep 1; see 4-shortcuts; t send-keys "?"; sleep 0.5; t send-keys BSpace
t send-keys -l "/proa"; sleep 1; see 5-proactive-in-the-menu

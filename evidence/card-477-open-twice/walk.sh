# With tm.sh: a second terminal in the same folder opens the conversation of the first.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
t send-keys "hello"; sleep .5; t send-keys Enter; wait_for "Hello from"; sleep 2
t new-window -d -n two "cd $D/proj; $X bash --norc"; sleep 1
say(){ t send-keys -t two -l "$1"; t send-keys -t two Enter; }
say "PS1='$ '; alias onlybash=$BIN; shopt -s expand_aliases; clear"; sleep 1
say "onlybash --continue"; wait_for "auto mode on" two; sleep 5
see "second with --continue" two; see "first while it is open twice"
t send-keys -t two C-c; sleep .4; t send-keys -t two C-c; sleep 6; see "first after the second has left"
say "clear; onlybash"; wait_for "auto mode on" two; sleep 5; see "second with a new conversation" two
t send-keys -t two -l "/resume hello"; sleep 1; t send-keys -t two Enter; sleep 5; see "second after resume" two
p=$(t list-panes -t two -F '#{pane_pid}'); kill -9 $(pgrep -P $p); sleep 7; see "first after the second was killed"

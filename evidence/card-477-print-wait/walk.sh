# With tm.sh and a stand-in model that starts a subagent in the background for "helper: CMD".
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I "$HELPER" $P & S=$!
t send-keys C-c; sleep .3; t send-keys C-c; wait_for "EXIT"
cat > $D/try.sh <<J
export PS1='$ '
p() { echo "\$ \$1"; shift; "\$@"; echo "exit code \$?"; echo; }
J
t new-window -n sh "cd $D/proj; $X bash --norc"; sleep 1
say(){ t send-keys -t sh -l "$1"; t send-keys -t sh Enter; }
say "PS1='$ '; clear; alias onlybash='$BIN --permission-mode=bypassPermissions'; shopt -s expand_aliases; clear"
sleep 1
say 'ONLYBASH_PRINT_BG_WAIT_CEILING_MS=8000 onlybash -p "helper: sleep 97"; echo "exit code $?"'
wait_for "exit code 0" sh; see "the wait ends after eight seconds" sh
say 'clear; ONLYBASH_PRINT_BG_WAIT_CEILING_MS=3000 onlybash -p --output-format json "helper: sleep 97" | python3 -c "import json,sys; o=json.load(sys.stdin); print({k: o.get(k) for k in (\"subtype\",\"result\",\"stopped_background_tasks\")})"'
wait_for "'subtype'" sh; sleep 1; see "the names in the JSON result" sh
say 'clear; onlybash -p "helper: sleep 12"; echo "exit code $?"'
wait_for "exit code 0" sh; see "with ten minutes the helper finishes" sh
say 'clear; pgrep -f "[s]leep 97" -u $UID -c'
sleep 2; see "nothing goes on" sh

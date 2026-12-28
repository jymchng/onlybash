# With tm.sh and a stand-in model that ends an answer with the finish_reason in the prompt.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I "$STANDIN" $P & S=$!; sleep 1
say(){ t send-keys -l "$1"; sleep .5; t send-keys Enter; }
say "stop: length"; sleep 4; say "stop: content_filter"; sleep 4; see "in the terminal"
t send-keys C-c; sleep .3; t send-keys C-c; wait_for "EXIT"
t new-window -n sh "cd $D/proj; $X bash --norc"; sleep 1
sh_(){ t send-keys -t sh -l "$1"; t send-keys -t sh Enter; }
sh_ "PS1='$ '; alias onlybash='$BIN --permission-mode bypassPermissions'; shopt -s expand_aliases; clear"; sleep 1
sh_ "onlybash -p 'stop: length'; echo end \$?"; sleep 4
sh_ "onlybash -p 'stop: content_filter' --output-format json | tr , '\\n' | grep -v :0"; sleep 4; see "with -p" sh
sh_ "clear; timeout -s TERM 8 $BIN --permission-mode bypassPermissions -p 'helper: x'; echo end \$?"; sleep 12; see "stopped while it waits" sh
sh_ "clear; onlybash -p 'big: a file of 228,000 bytes'; onlybash --settings '{\"sandbox\":{\"enabled\":true}}' -p 'big: in the sandbox'"; sleep 8; see "a long command" sh

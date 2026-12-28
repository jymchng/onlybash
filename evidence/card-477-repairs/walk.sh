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
sh_ "clear; U=0b6f7c1e-3f0a-4c55-9d0e-1c2d3e4f5a6b; onlybash -p --session-id \$U one; onlybash -p -r \$U two; onlybash -p --disable-slash-commands /simplify | head -1"; sleep 6
sh_ "$BIN daemon status | head -2; $BIN daemon stop; $BIN daemon status; echo end \$?"; sleep 4; see "flags and daemon status" sh
t kill-window -t sh; t new-window -n two "cd $D/proj; $X $BIN --permission-mode bypassPermissions"; wait_for "bypass permissions on" two; sleep 1
say2(){ t send-keys -t two -l "$1"; sleep .5; t send-keys -t two Enter; sleep 1; }
say2 "run: sleep 20"; say2 "/clear"; say2 "fix it"; see "a command and a message wait" two
t send-keys -t two Up; sleep 1; see "up takes back the message alone" two
t send-keys -t two C-u; t send-keys -t two Up; sleep 1; see "and then the command" two

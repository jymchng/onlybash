# With tm.sh and a stand-in model with two models that writes a line for every request.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I "$TWO" $P $D/requests & S=$!; sleep 1
t send-keys "hello"; sleep .5; t send-keys Enter; wait_for "Hello from"; sleep 2
t send-keys C-c; sleep .3; t send-keys C-c; wait_for "EXIT"; sleep 1
(cd $D/proj; $X $BIN config set providers.standin.discoverModels true; $X $BIN restart) # it tells its list of models
t new-window -n sh "cd $D/proj; $X bash --norc"; sleep 1
say(){ t send-keys -t sh -l "$1"; t send-keys -t sh Enter; }
say "PS1='$ '; alias onlybash=$BIN; shopt -s expand_aliases; clear"; sleep 1
: > $D/requests
for c in "/model standin-2" "/effort high" "/rename The parser" "/mcp" "/config verbose=true timeFormat=24h"; do say "onlybash -c -p '$c'; echo end \$?"; wait_for "$c" sh; sleep 3; done
say "wc -l < ../requests"; sleep 1; see "done without a request" sh
say "clear"; sleep 1
for c in "/model nosuch" "/effort huge" "/effort max" "/theme dark" "/config permissions.defaultMode=bypassPermissions"; do say "onlybash -c -p '$c'; echo end \$?"; sleep 3; done
see "refused with exit code 1" sh
say "clear; cat ~/.onlybash/settings.json; onlybash -c -p hi; tail -1 ../requests; onlybash -p '/model standin-2'"; sleep 6
see "what holds afterwards" sh

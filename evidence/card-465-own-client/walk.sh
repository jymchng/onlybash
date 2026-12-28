# add a server with a client of your own, sign in, look, sign out. EV: this folder. The "browser" is curl.
A=$((P+1)); python3 -I $EV/auth.py $A & S2=$!; mkdir -p $D/bin; ln -sf $BIN $D/bin/onlybash
printf '#!/bin/sh\nexec curl -sL -o /dev/null "$1"\n' > $D/bin/xdg-open; chmod +x $D/bin/xdg-open
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 1
t new-window -c $D/proj "$X PATH=$D/bin:$PATH DISPLAY=:9 PS1='$ ' sh"; sleep 1
t send-keys "onlybash mcp add -t http --client-id me --client-secret --callback-port 8123 own http://127.0.0.1:$A/mcp" Enter; sleep 2
t send-keys "opensesame"; sleep 1; see "the secret is asked for" 1
t send-keys Enter; sleep 1; t send-keys "clear; onlybash mcp get own" Enter; sleep 3; see "get" 1
t send-keys "clear; python3 -m http.server 8123 --bind 127.0.0.1 >/dev/null 2>&1 & sleep 1; onlybash mcp login own; kill %1" Enter; sleep 4; see "the port is used" 1
t send-keys "clear; onlybash mcp login own" Enter; sleep 3; see "signed in" 1
t select-window -t 0; t send-keys "/mcp" Enter; sleep 3; t send-keys Enter; sleep 1; see "the page"
t send-keys Down Enter; sleep 2; t send-keys Escape; sleep 1; see "signed out"
grep -c opensesame $D/home/.onlybash/mcp-auth.json; grep -rl opensesame $D/home $D/proj ${SHOTS:-$D/proj}; kill $S2

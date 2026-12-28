wait_for trust; t send-keys y Enter; wait_for "for agents"
t set-buffer -b p "$(printf 'def total(rows):\n    for row in rows:\n        print(row["n"])')"
t send-keys -l "Why does it stop?"; t send-keys C-j; t send-keys C-j
t paste-buffer -p -b p; sleep 1; see "A pasted function in the prompt"
t send-keys Enter; wait_for "Brewed"; sleep 1; see "The function in the conversation"
t set-buffer -b q "$(printf '1. Measure\n   - the start\n   - the first key\n2. Make faster\n   - a line of this list that takes more room than sixty columns and goes on below\n\tand a tab')"
t paste-buffer -p -b q; sleep .5; t send-keys Enter; wait_for "goes on below"; sleep 2; see "A list with levels"
t set -s set-clipboard on
if [ "$COLS" = 100 ]; then
 y=$(t capture-pane -p | grep -n '❯ Why' | head -1 | cut -d: -f1); 
 [ -n "$y" ] && { t send-keys -l $'\e[<0;3;'$y'M'; t send-keys -l $'\e[<32;20;'$((y+4))'M'; t send-keys -l $'\e[<32;60;'$((y+4))'M'; t send-keys -l $'\e[<0;60;'$((y+4))'m'; sleep 1; echo "---- copied"; t show-buffer | tee "$SHOTS/copied.txt"; }
fi
t send-keys -l "/exit"; t send-keys Enter; wait_for "EXIT"; sid=$($X $BIN sessions list 2>/dev/null | head -5); 
t respawn-pane -k "$X $BIN --continue; echo EXIT \$?; sleep 60"; wait_for "Why does"; sleep 1; see "The conversation resumed"

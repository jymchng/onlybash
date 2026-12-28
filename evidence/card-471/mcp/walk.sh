wait_for trust; sleep 1; t send-keys Down; sleep .3; t send-keys Enter; wait_for "for agents"
$X $BIN mcp add --scope user hangs -- sleep 600 >/dev/null
$X $BIN stop >/dev/null
t respawn-pane -k "$X $BIN; echo EXIT \$?; sleep 60"; sleep 1; wait_for "for agents"
t send-keys -l "What is in main.go?"; sleep .3; t send-keys Enter; sleep 9; see "Nine seconds after the first prompt"
if [ -z "${BEFORE:-}" ]; then
  s=$(date +%s%N); t send-keys -l "And the second?"; sleep .3; t send-keys Enter; wait_for "You said: And the second?"; see "The second prompt"; echo "second answer after $((($(date +%s%N)-s)/1000000)) ms"
  t send-keys -l "/mcp"; sleep .5; t send-keys Enter; sleep 2; see "What mcp says"; t send-keys Enter; sleep 1; see "The page of the server"
fi

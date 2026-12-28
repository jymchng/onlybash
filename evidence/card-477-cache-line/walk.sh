# With tm.sh and a stand-in model whose cache grows with each answer, and which reads nothing of it for "forget".
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I "$STANDIN" $P & S=$!; sleep 1
say(){ t send-keys -l "$1"; sleep .5; t send-keys Enter; }
say "hello"; wait_for "said: hello"; sleep 2; say "/usage"; sleep 2; see "after the first answer"; t send-keys Escape; sleep 1
for w in two forget three; do say "$w"; wait_for "said: $w"; sleep 2; done
say "/usage"; sleep 2; see "after a miss"; t send-keys Escape; sleep 1
say "/clear"; sleep 2; say "/usage"; sleep 2; see "after clear"

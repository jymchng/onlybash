. $EV/common.sh
start
say "/skills"; sleep 2; see 1-closed
t send-keys Right; sleep 1; see 2-open
t send-keys Down Down; sleep 0.5; t send-keys Space; sleep 0.5; see 3-switched; t send-keys Left; sleep 0.5; see 4-closed-again
t send-keys -l "/"; sleep 0.3; t send-keys -l "steward"; sleep 0.5; see 5-found; t send-keys Escape; sleep 0.3; t send-keys Escape; sleep 1; see 6-saved
cat $D/proj/.onlybash/settings.local.json

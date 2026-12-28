MORE=',"useAutoModeDuringPlan":false'
. $EV/common.sh
start --permission-mode plan
say "run: make test"; sleep 4; see 5-asked-without-the-judge; t send-keys Enter; sleep 4; see 6-after-yes
echo "judged:" $(cat $D/judged 2>/dev/null)

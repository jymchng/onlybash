MORE=',"permissions":{"defaultMode":"dontAsk"}'
. $EV/common.sh
start --permission-mode dontAsk
see x-start; say "/plan"; sleep 2; say "run: make test"; sleep 4; see 7-after-dontAsk
(cd $D/proj; $X $BIN -p --output-format stream-json --verbose --permission-mode plan "run: make test ;; run: ls") 2>&1 | grep -o "Plan mode is on: only[^\"\\]*\|notes.txt" | sort | uniq -c > $SHOTS/8-print.txt
echo "judged:" $(cat $D/judged 2>/dev/null)

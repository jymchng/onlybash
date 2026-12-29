# captures of part 3: what a daemon removes, and doctor's list; the real binary
T=/data/workspace/wt/tmp-493; B=/var/tmp/ob-round/bin-493; E=/data/workspace/wt/card-493c/evidence/card-493; mkdir -p $E
D=$T/run; [ -e $D ] && exit 9
mkdir -p $D/home $D/ob/daemon $D/repo $D/tmp $D/socks; [ -d "$D/repo" ] || exit 1
P=18493
setsid python3 /data/workspace/wt/card-493c/evidence/card-479/standin.py $P $T/standin.log >/dev/null 2>&1 & SP=$!
echo $SP > $T/standin.pid
echo "{\"provider\":\"standin\",\"providers\":{\"standin\":{\"api\":\"openai\",\"auth\":\"none\",\"baseUrl\":\"http://127.0.0.1:$P/v1\",\"model\":\"standin-1\"}}}" > $D/ob/settings.json
R="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob TMPDIR=$D/tmp ONLYBASH_SOCKET_DIR=$D/socks API_TIMEOUT_MS=30000 GIT_CONFIG_GLOBAL=/dev/null"
sleep 1
ob() { (cd $D/repo && timeout 60 $R $B "$@"); }
ob -p "Plan the garden" --dangerously-skip-permissions >/dev/null 2>&1; ob stop >/dev/null 2>&1
S=$(ls -d $D/ob/sessions/ses_* | head -1)
old() { mkdir -p "$(dirname "$2")"; head -c $1 /dev/zero > "$2"; touch -d '10 days ago' "$2"; }
old 3000000 $D/ob/daemon/.state-12345.tmp; old 200000 $S/memory/.transcript-7.tmp; old 5000000 $D/ob/bundles/0123456789abcdef.bundle
old 1000 $S/workspace/.mine-1.tmp; mkdir -p $D/tmp/onlybash-workflow-77; touch -d '10 days ago' $D/tmp/onlybash-workflow-77
for i in $(seq 10 40); do old 1000 $D/ob/debug/202601$i-000000.log; touch -d '100 days ago' $D/ob/debug/202601$i-000000.log; done
yes 'a line of the log of a daemon that runs for months' | head -c 12000000 >> $D/ob/daemon.log
python3 -c "import socket,sys; s=socket.socket(socket.AF_UNIX); s.bind('$D/socks/ses_dead.sock')"; touch -d '1 day ago' $D/socks/ses_dead.sock
list() { (cd $D && find ob/daemon ob/bundles ob/debug ob/daemon.log* tmp socks $(echo $S | sed "s#$D/##") -not -type d -printf '%10s %p\n' -o -name 'onlybash-workflow-*' -printf '       dir %p\n' | sort -k2 | awk '/debug/{n++;b+=$1;next}{print}END{print b, "ob/debug: " n " files"}'); }
list > $E/20-before.txt
ob doctor > $E/21-doctor-before.txt 2>&1
ob schedule list >/dev/null 2>&1; sleep 150
list > $E/22-after.txt
ob doctor > $E/23-doctor-after.txt 2>&1
grep -a "removed what" $D/ob/daemon.log > $E/24-daemon-log.txt
ob stop >/dev/null 2>&1
kill $SP

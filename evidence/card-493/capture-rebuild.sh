# captures of part 1: a damaged list, the real binary
T=/data/workspace/wt/tmp-493; B=/var/tmp/ob-round/bin-493; E=/data/workspace/wt/card-493/evidence/card-493; mkdir -p $E
D=$T/run; [ -e $D ] && exit 9
mkdir -p $D/home $D/ob $D/repo $D/repo2; [ -d "$D/repo" ] || exit 1
P=18493
setsid python3 /data/workspace/wt/card-493c/evidence/card-479/standin.py $P $T/standin.log >/dev/null 2>&1 & SP=$!
echo $SP > $T/standin.pid
echo "{\"provider\":\"standin\",\"providers\":{\"standin\":{\"api\":\"openai\",\"auth\":\"none\",\"baseUrl\":\"http://127.0.0.1:$P/v1\",\"model\":\"standin-1\"}}}" > $D/ob/settings.json
R="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob API_TIMEOUT_MS=30000 GIT_CONFIG_GLOBAL=/dev/null"
sleep 1
ob() { (cd $1 && shift && timeout 60 $R $B "$@"); }
for i in "Plan the garden" "Sort the photos"; do ob $D/repo -p "$i" --dangerously-skip-permissions >/dev/null 2>&1; done
ob $D/repo2 -p "Write the letter" --dangerously-skip-permissions > /dev/null 2>&1
tmux -L ob-493 -f /dev/null new-session -d -s s -x 100 -y 32 -c $D/repo "$R $B schedule add --daily 09:00 'check the mail'; sleep 30"; sleep 4; tmux -L ob-493 send-keys -t s y Enter; sleep 3; tmux -L ob-493 capture-pane -t s -p > $T/sched.out; tmux -L ob-493 kill-server
ob $D/repo schedule list > $E/01-before-schedule.txt 2>&1
ob $D/repo stop >/dev/null 2>&1
ls -la $D/ob/daemon > $T/ls1.out
f=$D/ob/daemon/state.json; n=$(stat -c %s $f); cp $f $T/whole.json
head -c $((n/2)) $T/whole.json > $T/half.json; rm $f; cp $T/half.json $f
snap() { tmux -L ob-493 capture-pane -t s -p > $E/$1.txt; tmux -L ob-493 capture-pane -t s -p -e > $E/$1.ansi; }
tui() { tmux -L ob-493 -f /dev/null new-session -d -s s -x $1 -y 32 -c $D/repo "$R $B --resume --dangerously-skip-permissions 2>$T/err.log; cat $T/err.log; sleep 30"; }
# what is said: print mode shows stderr
ob $D/repo schedule list > $E/02-told-at-the-next-start.txt 2>&1
ob $D/repo schedule list > $E/03-told-once.txt 2>&1
tui 100; sleep 6; snap 05-resume-100; tmux -L ob-493 kill-server
tui 60; sleep 6; snap 06-resume-60; tmux -L ob-493 kill-server
ob $D/repo doctor > $E/07-doctor.txt 2>&1
ob $D/repo stop >/dev/null 2>&1
# only the folders are left; the TUI starts the daemon itself
rm -f $f $f.last; printf 'no json' > $f
for w in 100 60; do
 tmux -L ob-493 -f /dev/null new-session -d -s s -x $w -y 32 -c $D/repo "$R $B"; sleep 8; snap 08-only-folders-$w; tmux -L ob-493 send-keys -t s /resume Enter; sleep 3; tmux -L ob-493 send-keys -t s Enter; sleep 3; snap 10-resumed-from-folders-$w; tmux -L ob-493 kill-server; ob $D/repo stop >/dev/null 2>&1; rm -f $f $f.last; printf 'no json' > $f; done
ls $D/ob/daemon > $E/09-files.txt
ob $D/repo stop >/dev/null 2>&1
kill $SP

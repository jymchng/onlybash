# goal-max: provider down, then back; the daemon restarted while it waits; the key refused; then `onlybash status`
. /tmp/walk/tm.sh; W=${W:-100}
echo down > $T/mode; mk away$W; putb; ob trust </dev/null >/dev/null 2>&1; : > $T/st.log
EX="ONLYBASH_MAX_RETRY_WAIT_MS=2000"; open g $W onlybash --permission-mode bypassPermissions --goal-max build-it --skip-clarify; sleep 4; trust g; sleep 14
echo "== provider down"; runs; shot g | grep -v "^ *$" | tail -9
echo "== onlybash status"; ob status </dev/null | sed -n '/^now/,$p'
tm kill-session -t g; ob stop </dev/null; echo ok > $T/mode; ob agents --json </dev/null >/dev/null; sleep 2
echo "== stopped and started again, provider is back"; runs; ob goal-max list </dev/null | head -5
for i in $(seq 50); do sleep 2; runs | grep -q completed && break; done; echo "== up to $((i*2)) s later"; runs
echo 401 > $T/mode; open g $W onlybash --permission-mode bypassPermissions --goal-max build-more --skip-clarify; sleep 14
echo "== key refused"; runs; shot g | grep -v "^ *$" | tail -9; ob status </dev/null | sed -n '/^now/,$p'
echo ok > $T/mode; key g "/goal-max resume"; sleep 9; echo "== resumed"; runs
tm kill-session -t g; endd; rm -rf $D

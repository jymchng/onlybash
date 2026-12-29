# goal-max while the provider answers in each wrong way
. /tmp/walk/tm.sh
for m in nonsense 429 500; do echo $m > $T/mode; mk m$m; putb; ob trust </dev/null >/dev/null 2>&1
EX="ONLYBASH_MAX_RETRY_WAIT_MS=2000"; open m$m 100 onlybash --permission-mode bypassPermissions --goal-max build-it --skip-clarify; sleep 4; trust m$m; sleep 12
echo "== $m"; runs; ob status </dev/null | sed -n '/^now/,$p'; tm kill-session -t m$m; endd; rm -rf $D; done; echo ok > $T/mode

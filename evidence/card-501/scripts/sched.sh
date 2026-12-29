# sched.sh OLD NEW: a repeating schedule goes from OLD to NEW, back, and forward again.
. /data/workspace/wt/tmp-501/tm.sh
mk sched; rm -rf $D/repo/.git; put $1; ob -p one </dev/null
open sch 100 "onlybash schedule add --every 2h 'look'"; sleep 3; tm send-keys -t sch y Enter; sleep 2
for v in $1 $2 $1 $2; do put $v; ob -p next --continue </dev/null >/dev/null 2>&1; echo "== daemon $(ob status </dev/null | sed -n 's/version: *//p')"; ob schedule list </dev/null | cut -c1-120; done
tm kill-server; endd; rm -rf $D

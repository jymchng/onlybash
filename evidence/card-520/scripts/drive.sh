#!/bin/bash
# drive.sh BINARY OUT WHAT: runs the binary in tmux with the stand-ins; captures go to OUT/WHAT-WIDTH.
B=$1 OUT=$2 WHAT=$3
C=.; D=/tmp/demo
T="tmux -L ob520"
mkdir -p $D/ob $D/home $D/project $D/mcp $OUT
[ -d $D/project/.git ] || { GIT_CONFIG_GLOBAL=/dev/null git -C $D/project init -q; printf 'package parser\n' > $D/project/parser.go; }
mkdir -p $D/sock
cat > $D/ob.sh <<X
#!/bin/bash
exec env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/sock GIT_CONFIG_GLOBAL=/dev/null $B "\$@"
X
chmod +x $D/ob.sh; B=$D/ob.sh
dpid() { python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' $D/ob/daemon.lock 2>/dev/null; }
endd() { p=$(dpid); [ -n "$p" ] && tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob" && kill $p; sleep 2; }
printf '{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:18520/v1","model":"standin-1"}},"permissions":{"defaultMode":"acceptEdits","allow":["Bash","mcp__notes"],"deny":["Bash(forbidden-thing:*)"]}}\n' > $D/ob/settings.json
python3 -I $C/sim.py 18520 & S=$!
( cd $D/mcp; exec python3 -I $C/notes.py 18521 ) & N=$!
trap 'kill $S $N 2>/dev/null; $T kill-server 2>/dev/null; endd' EXIT
sleep 1
clean() { sed -e "s#$D#/tmp/demo#g" -e "s#$(hostname)#host#g"; }
cap() { mkdir -p $OUT/$WHAT-$W; $T capture-pane -p -t x | clean > $OUT/$WHAT-$W/$1.txt; $T capture-pane -p -e -t x | clean > $OUT/$WHAT-$W/$1.ansi; }
key() { $T send-keys -t x "$@"; sleep ${P:-0.7}; }
say() { $T send-keys -t x -l "$1"; sleep 0.5; $T send-keys -t x Enter; sleep ${P:-3}; }
open() { $T kill-server 2>/dev/null; sleep 0.3; $T new-session -d -s x -x $W -y 34 -c $D/project "$B"; sleep 5; $T capture-pane -p -t x | grep -q 'Do you trust' && { $T send-keys -t x Down; sleep 0.5; $T send-keys -t x Enter; sleep 3; }; true; }
. $C/$WHAT.sh

#!/bin/bash
# drive.sh BINARY OUT WHAT: runs the binary with the stand-ins, in a home of its own; captures go to OUT/WHAT…
B=$1 OUT=$2 WHAT=$3
C=$(dirname "$(readlink -f "$0")"); D=${DEMO:-/tmp/demo}
T="tmux -L ob529"
mkdir -p "$D/ob" "$D/home" "$D/project" "$D/sock" "$OUT"
[ -d "$D/project/.git" ] || { GIT_CONFIG_GLOBAL=/dev/null git -C "$D/project" init -q; printf 'package parser\n' > "$D/project/parser.go"
  base64 -d > "$D/project/pic.png" <<< iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==; }
cat > "$D/ob.sh" <<X
#!/bin/bash
exec env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/sock ONLYBASH_MANAGED_SETTINGS=$D/managed.json GIT_CONFIG_GLOBAL=/dev/null $B "\$@"
X
chmod +x "$D/ob.sh"; B=$D/ob.sh
dpid() { python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' "$D/ob/daemon.lock" 2>/dev/null; }
endd() { p=$(dpid); [ -n "$p" ] && tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob" && kill "$p"; sleep 2; }
printf '{"provider":"standin","maxOutputTokens":128000,"providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:18529/v1","model":"standin-1"}},"modelPricing":{"standin-1":{"input":5,"output":25}},"permissions":{"defaultMode":"acceptEdits","allow":["Bash","mcp__oldsse","mcp__socket"]}}\n' > "$D/ob/settings.json"
python3 -I "$C/sim.py" 18529 "$D/model.log" & S=$!
python3 -I "$C/notes.py" 18530 "$D/mcp.log" & N=$!
trap 'kill $S $N 2>/dev/null; $T kill-server 2>/dev/null; endd' EXIT
sleep 1
clean() { sed -e "s#$D#/tmp/demo#g" -e "s#$(hostname)#host#g"; }
cap() { mkdir -p "$OUT/$WHAT-$W"; $T capture-pane -p -t x | clean > "$OUT/$WHAT-$W/$1.txt"; $T capture-pane -p -e -t x | clean > "$OUT/$WHAT-$W/$1.ansi"; }
key() { $T send-keys -t x "$@"; sleep "${P:-0.7}"; }
say() { $T send-keys -t x -l "$1"; sleep 0.5; $T send-keys -t x Enter; sleep "${P:-3}"; }
open() { $T kill-server 2>/dev/null; sleep 0.3; $T new-session -d -s x -x "$W" -y 34 -c "$D/project" "$B $*"; sleep 6; case $($T capture-pane -p -t x) in *'[y/n]'*) key y; key Enter; sleep 4;; *'Do you trust'*) key Down; key Enter; sleep 3;; esac; }
run() { n=$1; shift; mkdir -p "$OUT/$WHAT"; { echo "\$ onlybash $(printf '%q ' "$@")"; S0=$(date +%s); ( cd "$D/project"; timeout 60 "$B" "$@" </dev/null ); echo "exit $? after $(( $(date +%s)-S0 )) s"; } 2>&1 | clean > "$OUT/$WHAT/$n.txt"; }
. "$C/$WHAT.sh"

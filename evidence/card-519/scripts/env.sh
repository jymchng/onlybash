# env.sh: sourced by each walk. Temporary home, own daemon, own tmux server; stops only what it started.
T=${T:-$PWD}; BIN=${BIN:-onlybash}; S=${S:-/tmp/ob519}
mk() { D=$T/w/$1; mkdir -p $D/home $D/ob $D/repo $D/st $S/$1; SOCK=$S/$1; PORT=$(python3 -Ic 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
 printf '{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:%s/v1","model":"standin-1"}},"modelPricing":{"standin-1":{"input":100,"output":100}}%s}\n' $PORT "$SET" > $D/ob/settings.json
 echo ok > $D/st/mode; : > $D/st/log; python3 -I $T/st.py $PORT $D/st 2>$D/st/err & STPID=$!
 [ -n "$NOGIT" ] || { git -C $D/repo init -q; printf 'one\ntwo\nthree\n' > $D/repo/a.txt; git -C $D/repo add -A; git -C $D/repo -c user.name=w -c user.email=w@localhost commit -qm first; }; }
E() { (cd $D/repo && env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$SOCK $EX "$@"); }
ob() { E timeout ${TMO:-90} $BIN "$@"; }
trustit() { ob trust </dev/null >/dev/null 2>&1; }
dpid() { python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' $D/ob/daemon.lock 2>/dev/null; }
mine() { [ -n "$1" ] && tr '\0' '\n' < /proc/$1/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob"; }
endd() { p=$(dpid); mine "$p" && kill $p && for i in $(seq 60); do kill -0 $p 2>/dev/null || break; sleep .2; done; kill $STPID 2>/dev/null; }
kill9() { p=$(dpid); mine "$p" && kill -9 $p; }
api() { m=$1; u=$(python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["url"])' $D/ob/daemon.lock); curl -s -m 20 -X $m -H "Authorization: Bearer $(cat $D/ob/daemon/control.key)" -H 'Content-Type: application/json' "$u$2" ${3:+-d "$3"}; }
tm() { tmux -L ob-519 -f /dev/null "$@"; }
open() { n=$1; w=$2; shift 2; tm new-session -d -s $n -x $w -y ${H:-40} "cd $D/repo && env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$SOCK $EX $BIN $*; sleep 1000"; }
key() { n=$1; shift; printf %s "$*" | tm load-buffer -; tm paste-buffer -p -t $n; sleep .5; tm send-keys -t $n Enter; }
shot() { tm capture-pane -p -t $1 | sed 's/[ ]*$//' | cat -s; }
waitfor() { for i in $(seq ${3:-60}); do shot $1 | grep -q "$2" && return; sleep .5; done; echo "(never showed: $2)"; }
trustkey() { waitfor $1 "trust this" 60; for i in 1 2 3 4 5 6; do shot $1 | grep -q "❯ Yes" && break; sleep 1.2; tm send-keys -t $1 Down; sleep .8; done; tm send-keys -t $1 Enter; }

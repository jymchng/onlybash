# env.sh: sourced. mk NAME anthropic|openai [SETTINGS]: a home of its own, its daemon and the stand-in provider. Stops only what it started.
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd); T=${T:-/tmp/ob526}; BIN=${BIN:-onlybash}
mk() { D=$T/$1; rm -rf $D; mkdir -p $D/home $D/ob $D/repo $D/st $D/s; PORT=$(python3 -Ic 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
 U=http://127.0.0.1:$PORT; [ $2 = openai ] && U=$U/v1
 P='"modelPricing":{"big-1":{"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75},"small-1":{"input":1,"output":5,"cacheRead":0.1,"cacheWrite":1.25}}'
 echo "{\"provider\":\"standin\",\"model\":\"big-1\",\"providers\":{\"standin\":{\"api\":\"$2\",\"auth\":\"none\",\"local\":true,\"baseUrl\":\"$U\"}},${NOPRICE:-$P}$3}" > $D/ob/settings.json
 : > $D/st/bill; python3 -I $HERE/bill.py $PORT $D/st 2> $D/st/err & STPID=$!; git -C $D/repo init -q; sleep .5; }
E_() { (cd $D/repo && env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/s $EX "$@"); }
ob() { E_ timeout ${TMO:-100} $BIN "$@"; }
endd() { p=$(python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' $D/ob/daemon.lock 2>/dev/null); [ -n "$p" ] && tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob" && kill $p; kill $STPID 2>/dev/null; wait $STPID 2>/dev/null; }
bill() { python3 -I $HERE/sum.py $D/st "$@"; }

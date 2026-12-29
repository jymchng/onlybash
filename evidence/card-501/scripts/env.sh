# env.sh: sourced. D is the walk's folder; ob runs its installed program.
T=/data/workspace/wt/tmp-501; PP=18501; MP=18502
mk() { D=$T/w/$1; mkdir -p $D/home/.local/bin $D/ob $D/repo $D/sock; git -C $D/repo init -q 2>/dev/null
 printf '{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:%s/v1","model":"standin-1"}}}\n' $MP > $D/ob/settings.json; B=$D/home/.local/bin/onlybash; }
put() { tar -xzf $T/rel/$1/onlybash_0.8.$1_linux_amd64.tar.gz -C $D/home/.local/bin onlybash; }
E() { [ -d "$D/repo" ] || exit 1; (cd $D/repo && env -i PATH=$D/home/.local/bin:/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/sock GIT_CONFIG_GLOBAL=/dev/null HTTPS_PROXY=http://127.0.0.1:$PP SSL_CERT_FILE=$T/ca.pem CURL_CA_BUNDLE=$T/ca.pem $EX "$@"); }
ob() { E timeout 90 $B "$@"; }
dpid() { python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' $D/ob/daemon.lock 2>/dev/null; }
endd() { p=$(dpid); [ -n "$p" ] && tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob" && kill $p && for i in $(seq 60); do kill -0 $p 2>/dev/null || break; sleep .2; done; }

# env.sh: sourced. D is the walk's folder; ob runs its installed program.
T=/tmp/walk; PP=18511; MP=18512
mk() { D=$T/w/$1; mkdir -p $D/home/.local/bin $D/ob $D/repo $D/sock; git -C $D/repo init -q 2>/dev/null
 printf '{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:%s/v1","model":"standin-1"}}}\n' $MP > $D/ob/settings.json; B=$D/home/.local/bin/onlybash; }
put() { tar -xzf $T/rel/$1/onlybash_0.8.$1_linux_amd64.tar.gz -C $D/home/.local/bin onlybash; }
E() { [ -d "$D/repo" ] || exit 1; (cd $D/repo && env -i PATH=$D/home/.local/bin:/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/sock GIT_CONFIG_GLOBAL=/dev/null HTTPS_PROXY=http://127.0.0.1:$PP SSL_CERT_FILE=$T/ca.pem CURL_CA_BUNDLE=$T/ca.pem $EX "$@"); }
ob() { E timeout 90 $B "$@"; }
dpid() { python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["pid"])' $D/ob/daemon.lock 2>/dev/null; }
endd() { p=$(dpid); [ -n "$p" ] && tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "ONLYBASH_HOME=$D/ob" && kill $p && for i in $(seq 60); do kill -0 $p 2>/dev/null || break; sleep .2; done; }
putb() { rm -f $D/home/.local/bin/onlybash; ln ${BIN:-/var/tmp/ob-round/bin-505} $D/home/.local/bin/onlybash 2>/dev/null || cp ${BIN:-/var/tmp/ob-round/bin-505} $D/home/.local/bin/onlybash; rm -rf $D/repo/.git; }
kill9() { p=$(dpid); tr '\0' '\n' < /proc/$p/environ | grep -qx "ONLYBASH_HOME=$D/ob" && kill -9 $p; }
api() { m=$1; u=$(python3 -Ic 'import json,sys;print(json.load(open(sys.argv[1]))["url"])' $D/ob/daemon.lock); curl -s -m 20 -X $m -H "Authorization: Bearer $(cat $D/ob/daemon/control.key)" -H 'Content-Type: application/json' "$u$2" ${3:+-d "$3"}; }
runs() { api GET /v1/workflow-runs | python3 -Ic 'import json,sys
for r in json.load(sys.stdin).get("workflow_runs", []): print("  run:", r["state"], r.get("pause_reason",""), r["phase"], "attempt", r.get("attempt"), "tasks", len(r.get("phase_tasks") or []))'; }
asks() { api GET "/v1/approvals?state=pending" | python3 -Ic 'import json,sys
for a in json.load(sys.stdin)["approvals"]: print("  question:", a["approval_id"], (a.get("questions") or [{}])[0].get("question","")[:150].replace("\n"," "))'; }

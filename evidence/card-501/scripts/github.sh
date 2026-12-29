# github.sh OLD: once from GitHub itself, and the daemon killed (-9) while it waits to make way.
. /data/workspace/wt/tmp-501/env.sh
mk gh; put $1; EX="env -u HTTPS_PROXY -u SSL_CERT_FILE -u CURL_CA_BUNDLE"
rm -rf $D/repo/.git; ob -p one </dev/null; ob --bg -n long --permission-mode bypassPermissions 'tool: bash {"command":"sleep 300; echo long >> long.txt"}' </dev/null | head -1; sleep 2
echo "\$ onlybash update"; ob update </dev/null 2>&1 | grep -v '^$' | sed -n '1,2p;$p'; ls -A $D/home/.local/bin
p=$(dpid); tr '\0' '\n' < /proc/$p/environ | grep -qx "ONLYBASH_HOME=$D/ob" && kill -9 $p; echo "daemon killed with -9 while it waited"; sleep 1
echo "\$ onlybash -p two --continue"; ob -p two --continue </dev/null; ob status </dev/null | sed -n 's/version: */daemon /p'; ob agents --json --all </dev/null 2>/dev/null | python3 -Ic 'import json,sys
for a in json.load(sys.stdin): print(a["state"], a.get("name","-"))'
endd; rm -rf $D

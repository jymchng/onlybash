# work.sh OLD NEW NAME: everything at work at once, then `onlybash update` in another terminal.
. /data/workspace/wt/tmp-501/tm.sh
old=$1; echo $2 > $T/latest; mk $3; put $old; C=$T/cap/$3; mkdir -p $C
ts() { date +%T; }
snap() { for t in ${*:-q turn shell flow web}; do tm has-session -t $t 2>/dev/null && { shot $t > $C/$N-$t.txt; tm capture-pane -e -p -t $t > $C/$N-$t.ansi; }; done; }
open q 100 onlybash --permission-mode manual; sleep 4; trust q
for t in turn shell flow; do open $t 100 onlybash --permission-mode bypassPermissions; sleep 4; done
N=0
key q 'tool: bash {"command":"echo asked >> asked.txt"}'
key turn 'tool: bash {"command":"sleep 45; echo turn >> turn.txt"}'
key shell 'tool: bash {"command":"sleep 70; echo shell >> shell.txt","run_in_background":true}'
key flow 'tool: workflow {"script":"export const meta = {name: \"three\", description: \"three agents\"}\nconst a = await agent(\"drip 15 one\")\nconst b = await agent(\"drip 16 two\")\nreturn a + b"}'
ob --bg -n bga --permission-mode bypassPermissions "drip 50 bga" </dev/null 2>&1 | head -3
open web 100 onlybash web; 
sleep 2; at=$(date -d '+75 sec' '+%F %H:%M'); echo "schedule at $at, now $(ts)"
open sch 100 "onlybash schedule add --at '$at' 'drip 2 scheduled'"; sleep 3; tm send-keys -t sch y Enter; sleep 2; shot sch | tail -12
snap; echo "== $(ts) update"; ob update </dev/null 2>&1 | grep -v '^$' | grep "updated\|daemon\|onlybash:"
open late 100 onlybash --permission-mode bypassPermissions; sleep 6; key late 'typed after the update'
for N in 1 2 3 4 5 6 7 8; do sleep 20; echo "== $(ts) daemon $(ob status </dev/null | sed -n 's/version: *//p') pid $(dpid); files: $(cd $D/repo; ls | tr '\n' ' ')"; snap q turn shell flow late web; ob agents --json --all </dev/null 2>/dev/null | python3 -Ic 'import json,sys
for a in json.load(sys.stdin): print("  ",a.get("state"),a.get("name","")[:40], (a.get("error") or "")[:80] if isinstance(a.get("error"),str) else a.get("error") or "")'
[ $N = 6 ] && tm send-keys -t q Enter; done
ob schedule list </dev/null | cut -c1-150

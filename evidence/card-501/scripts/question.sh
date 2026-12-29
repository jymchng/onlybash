# question.sh OLD NEW NAME: a question waits for its person while OnlyBash is updated.
. /data/workspace/wt/tmp-501/tm.sh
old=$1; echo $2 > $T/latest; mk $3; put $old; C=$T/cap/$3; mkdir -p $C; ts() { date +%T; }
snap() { shot $1 > $C/$2.txt; tm capture-pane -e -p -t $1 > $C/$2.ansi; }
open q ${W:-100} onlybash --permission-mode manual; sleep 4; trust q
open t2 ${W:-100} onlybash --permission-mode manual; sleep 4; key t2 hello; sleep 3
sid=$(ob agents --json --all </dev/null | python3 -Ic 'import json,sys;print(json.load(sys.stdin)[0]["session_id"])')
key q 'tool: bash {"command":"echo asked >> asked.txt"}'
open web 100 onlybash web; sleep 3; code=$(shot web | sed -n 's/.*#code=//p'); python3 web.py $code $D/web.json $sid 'from the browser, before'
at=$(date -d '+60 sec' '+%F %H:%M'); open sch 100 "onlybash schedule add --at '$at' 'scheduled'"; sleep 3; tm send-keys -t sch y Enter; sleep 2; shot sch | grep saved
echo "== $(ts) update"; ob update </dev/null 2>&1 | grep "updated\|The daemon"; sleep 2
key t2 'typed after the update'; sleep 3; snap t2 1-other-terminal-3-s-later
python3 web.py - $D/web.json $sid 'from the browser, after the update'
sleep 60; echo "== $(ts)"; snap t2 2-other-terminal-a-minute-later; snap q 3-the-question
ob schedule list </dev/null | cut -c1-140
tm send-keys -t q Enter; sleep 12; echo "== $(ts) answered; daemon $(ob status </dev/null | sed -n 's/version: *//p')"; snap q 4-answered; snap t2 5-other-terminal-after-the-switch
python3 web.py - $D/web.json $sid 'from the browser, after the switch'; sleep 3; snap t2 6-other-terminal-end; cat $D/repo/asked.txt
ob schedule list </dev/null | cut -c1-140
tm kill-server; endd; rm -rf $D

. /data/workspace/wt/tmp-501/env.sh
for v in ${*:-203 201 165 142}; do mk r$v; put 204; echo "=== home of v0.8.204 in v0.8.$v"
python3 - $D/ob/settings.json <<'P'
import json,sys
p=sys.argv[1]; s=json.load(open(p)); s.update({"useAutoModeDuringPlan":False,"maxProseWidth":90,"permissions":{"deny":["Bash(echo denied*)"],"ask":["Bash(echo asks*)"],"allow":["Bash(echo allowed*)"]}}); json.dump(s,open(p,'w'),indent=1)
P
cp $D/ob/settings.json $D/before.json
for m in plan manual dontAsk acceptEdits; do eval "s_$m=$(ob -p "start $m" --permission-mode $m --output-format json </dev/null 2>/dev/null | grep -o 'ses_[a-z0-9]*' | head -1)"; done; echo "$s_plan $s_manual"
ask() { for m in plan manual dontAsk acceptEdits; do eval "s=\$s_$m"; for w in denied asks allowed other; do ob --resume $s -p "tool: bash {\"command\":\"echo $w-$m-$1 >> ran.txt\"}" </dev/null >$D/last 2>&1 || true; done; done; echo "$1 ran: $(grep -- "-$1" $D/repo/ran.txt | sed "s/-$1//" | tr '\n' ' ')"; tail -1 $D/last | cut -c1-200; }
ask new; put $v; ob --version </dev/null; ob agents --json </dev/null 2>&1 >/dev/null | head -4 | cut -c1-200; ask old
ob config set editorMode vim </dev/null 2>&1 | tail -1 | cut -c1-160; diff <(python3 -m json.tool --sort-keys $D/before.json) <(python3 -m json.tool --sort-keys $D/ob/settings.json)
put 204; ask again; ob version </dev/null | cut -c1-20
endd; rm -rf $D; done

# dontask.sh NEW OLD: the mode that is saved for a dontAsk conversation, after each version resumed it without naming a mode.
. /data/workspace/wt/tmp-501/env.sh
mk da; rm -rf $D/repo/.git; put $1; s=$(ob -p start --permission-mode dontAsk --output-format json </dev/null 2>/dev/null | grep -o 'ses_[a-z0-9]*' | head -1)
mode() { ob stop </dev/null >/dev/null 2>&1; python3 -Ic 'import json,sys
for x in json.load(open(sys.argv[1]))["sessions"]:
  print("  saved:", {k:v for k,v in x.items() if "mode" in k.lower() or "ceiling" in k.lower()}, {k:v for k,v in (x.get("resources") or {}).items() if "mode" in k.lower()})' $D/ob/daemon/state.json; ls $D/repo; }
echo "started with $1"; mode
for v in $1 $2 $1; do put $v; ob --resume $s -p "tool: bash {\"command\":\"echo x > by-$v.txt\"}" </dev/null >/dev/null 2>&1; echo "resumed with $v"; mode; rm -f $D/repo/by-*; done
endd; rm -rf $D

# print.sh anthropic|openai: what -p, `onlybash usage` and the provider say of the same work.
. "$(dirname "$0")/env.sh"; A=$1; export EX=""
AGENT='["task",{"agent_id":"a","description":"a","input":"go @@[{\"calls\":[[\"bash\",{\"command\":\"echo sub\"}]]},{\"text\":\"sub done\",\"out\":300}]"}]'
FLOW='["workflow",{"script":"export const meta={name:\"w\",description:\"d\",phases:[{title:\"P\"}]}\nphase(\"P\")\nconst r=await parallel([1,2,3].map(i=>()=>agent(\"n\"+i+\" @@[{\\\"text\\\":\\\"x\\\",\\\"out\\\":500}]\",{label:\"n\"+i})))\nreturn r.join()"}]'
approve() { ob hooks list --json </dev/null 2>/dev/null | python3 -Ic 'import re,sys; print("\n".join(sorted(set(re.findall(r"\"(?:approval_)?hash\": *\"([^\"]+)\"", sys.stdin.read())))))' | while read -r h; do [ -n "$h" ] && ob hooks approve --user --hash "$h" </dev/null >/dev/null 2>&1; done; }
one() { # NAME SETTINGS FLAGS PROMPT
 [ -z "$ONLY" ] || case " $ONLY " in *" $1 "*) ;; *) return;; esac
 mk $A-$1 $A "$2"; ob trust </dev/null >/dev/null 2>&1; approve; ob -p --output-format json $3 "$4" </dev/null > $D/out.json 2> $D/err.txt; sleep ${W:-1}
 echo "== $1"; bill -v
 python3 -Ic 'import json,sys
o=json.load(open(sys.argv[1])); u=o.get("usage",{}); c=o.get("total_cost_usd")
print("json    in %s, out %s, read %s, write %s: $%s · %s · %s" % (u.get("input_tokens"),u.get("output_tokens"),u.get("cache_read_input_tokens"),u.get("cache_creation_input_tokens"),c,o.get("subtype"),str(o.get("result"))[:90]))
print("models ", {k:(v["inputTokens"],v["outputTokens"],v["cacheReadInputTokens"],v["cacheCreationInputTokens"],v["costUSD"]) for k,v in (o.get("modelUsage") or {}).items()})' $D/out.json
 ob usage --json < /dev/null | python3 -Ic 'import json,sys
o=json.load(sys.stdin)["total"]; print("usage   in %(input_tokens)s, out %(output_tokens)s, read %(cache_read_tokens)s, write %(cache_write_tokens)s: $%(cost_usd)s" % o)'
 head -c 600 $D/err.txt; endd; echo; }
SH='["bash",{"command":"echo hi"}]'
B=--permission-mode\ bypassPermissions
one plain '' "$B" "do @@[{\"calls\":[$SH]},{\"text\":\"done\",\"out\":200,\"think\":150}]"
one hour ',"promptCacheTTL":"1h"' "$B" "do @@[{\"calls\":[$SH]},{\"text\":\"done\",\"out\":200}]"
one cut '' "$B" "do @@[{\"calls\":[$SH],\"break\":1},{\"text\":\"done\",\"out\":200}]"
one error '' "$B" "do @@[{\"calls\":[$SH],\"err\":529},{\"text\":\"done\",\"out\":200}]"
one judge '' "--permission-mode auto" 'do @@[{"calls":[["bash",{"command":"python3 -c 1"}]]},{"text":"done"}]'
one hooks ',"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"prompt","prompt":"fine?","model":"small-1"}]}],"Stop":[{"hooks":[{"type":"agent","prompt":"fine?"}]}]}' "$B" "do @@[{\"calls\":[$SH]},{\"text\":\"done\"}]"
one agent '' "$B" "do @@[{\"calls\":[$AGENT]},{\"text\":\"waiting\"},{\"text\":\"done\"}]"
one flow '' "$B" "do @@[{\"calls\":[$FLOW]},{\"text\":\"waiting\"},{\"text\":\"done\"}]"
one search ',"webSearch":"provider"' "$B" 'do @@[{"calls":[["web_search",{"query":"golang news"}]]},{"text":"done"}]'

BIG='["bash",{"command":"seq -f line%06.0f 1 2700"}]'; NBIG="$BIG,$BIG,$BIG,$BIG"
one compact ',"autoCompactTokens":100000' "$B" "do @@[{\"calls\":[$NBIG]},{\"calls\":[$NBIG]},{\"calls\":[$NBIG]},{\"calls\":[$SH]},{\"text\":\"done\",\"out\":200}]"

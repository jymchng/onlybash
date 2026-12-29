cd $D/project; mkdir -p $OUT/$WHAT
run() { n=$1; shift; { echo "\$ onlybash $(printf '%q ' "$@")"; S0=$(date +%s); timeout 60 $B "$@" </dev/null; echo "exit $? after $(( $(date +%s)-S0 )) s"; } 2>&1 | clean > $OUT/$WHAT/$n.txt; }
run background -p "bg: sleep 8; echo built" --output-format json
run init -p "hello" --output-format stream-json --verbose
run agent-refused -p "ask an agent" --output-format stream-json --verbose
run refused -p "too much" --output-format json

#!/bin/bash
# cli.sh: rows of docs/parity.md and fixes of Claude Code's changelog, tried in the built program.
BIN=${BIN:-onlybash}; HERE=$(cd "$(dirname "$0")" && pwd); D=${D:-/tmp/ob-538}; P=18538; L=$D/req.jsonl
rm -rf $D; mkdir -p $D/home/.onlybash $D/p $D/other $D/home/.claude; cd $D/p; git init -q; git config user.email a@example.com; git config user.name a
python3 -I "$HERE/model.py" $P $L & M=$!; sleep 1
S='"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:'$P'/v1","model":"standin-1"}}'
set_(){ echo "{$S$1}" > $D/home/.onlybash/settings.json; }; set_
echo '{}' > $D/managed.json
E="env -i PATH=$PATH TERM=dumb LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash ONLYBASH_MANAGED_SETTINGS=$D/managed.json GIT_CONFIG_GLOBAL=$D/gitconfig"
printf '[user]\nname=a\nemail=a@example.com\n[init]\ndefaultBranch=main\n[protocol "file"]\nallow=always\n' > $D/gitconfig
O="$E timeout 60 $BIN"; Y=--dangerously-skip-permissions
trap '$E $BIN stop >/dev/null 2>&1; kill $M' EXIT
n(){ echo; echo "#### $*"; }
has(){ tail -${N:-1} $L | python3 -Ic 'import sys; t=sys.stdin.read(); [print(k, k in t) for k in sys.argv[1:]]' "$@"; }
tools(){ tail -1 $L | python3 -Ic 'import json,sys; print([t["function"]["name"] for t in json.loads(sys.stdin.read()).get("tools",[])])'; }
. "${1:-$HERE/steps.sh}"

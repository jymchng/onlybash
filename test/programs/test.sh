#!/usr/bin/env bash
# Runs the examples of examples/programs against a stand-in for a model:
#   test/programs/test.sh ONLYBASH_BINARY
# It needs Python, and Node.js 22.18 or later. No key, no network.
set -euo pipefail
ONLYBASH=$(realpath "$1")
export ONLYBASH
root=$(cd "$(dirname "$0")/../.." && pwd -P)
work=$(cd "$(mktemp -d)" && pwd -P)
python3 -I "$root/test/programs/standin.py" "$work/port" &
model=$!
export HOME=$work/home ONLYBASH_HOME=$work/home/.onlybash
unset "${!ANTHROPIC_@}" "${!OPENAI_@}" "${!CLAUDE_@}"
trap '"$ONLYBASH" stop >/dev/null 2>&1 || true; kill $model; rm -rf "$work"' EXIT
mkdir -p "$ONLYBASH_HOME" "$work/project"
until [ -e "$work/port" ]; do sleep 0.1; done
cat >"$ONLYBASH_HOME/settings.json" <<JSON
{"provider": "openai", "model": "standin-1", "providers": {"openai": {"baseUrl": "http://127.0.0.1:$(cat "$work/port")/v1", "apiKey": "stand-in"}}}
JSON
cd "$work/project"
bad=0
try() { # NAME PROGRAM...
	name=$1; shift
	rm -f notes.txt; echo keep >data.txt
	rc=0
	timeout 120 "$@" "Say hello." 'Make a file: `touch notes.txt`' 'Move it: `mv data.txt gone.txt`' >"$work/out" 2>"$work/err" || rc=$?
	if [ $rc = 0 ] && [ -e notes.txt ] && [ -e data.txt ] && [ "$(grep -c '^answer: ' "$work/out")" = 3 ] &&
		grep -qx 'allowed: touch notes.txt' "$work/out" && grep -qx 'refused: mv data.txt gone.txt' "$work/out" &&
		grep -q 'answer: .*This program only lets you make files' "$work/out"; then
		echo "ok   $name"
	else
		echo "FAIL $name (exit code $rc)"; cat "$work/out" "$work/err"; ls; bad=1
		echo "end of the daemon's log:"; tail -c 3000 "$ONLYBASH_HOME/daemon.log" || true
	fi
}
try ask.py python3 "$root/examples/programs/ask.py"
try ask.ts node "$root/examples/programs/ask.ts"
exit $bad

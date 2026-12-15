#!/usr/bin/env bash
# model-gate.sh — fails unless /model works end to end.
#
#   scripts/model-gate.sh
#
# Runs the TestModelGate* tests in internal/tui: a real OnlyBash server, a
# stub model endpoint that records each model requested, and the TUI's own
# key handling for /model. The gate requires every expected test to run and
# pass, so deleting or renaming a test cannot silently pass the gate.
set -euo pipefail
cd "$(dirname "$0")/.."

log=$(mktemp)
trap 'rm -f "$log"' EXIT

set +e
go test ./internal/tui/ -run '^TestModelGate' -count=1 -v >"$log" 2>&1
code=$?
set -e
cat "$log"

expected=(
	TestModelGateSessionOnlyAppliesToCurrentSession
	TestModelGateDefaultSavesForNewSessions
	TestModelGateViewedSessionIsRetargeted
	TestModelGateSessionChoiceSurvivesReattach
)
missing=0
for name in "${expected[@]}"; do
	if ! grep -q -- "^--- PASS: $name " "$log"; then
		echo "model-gate: $name did not pass" >&2
		missing=1
	fi
done
if grep -q -- '^--- FAIL:' "$log"; then
	missing=1
fi
if [ "$missing" -ne 0 ] || [ "$code" -ne 0 ]; then
	echo "MODEL GATE FAILED: /model is broken" >&2
	exit 1
fi
echo "model-gate: ok (${#expected[@]} tests)"

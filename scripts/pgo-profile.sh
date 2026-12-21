#!/usr/bin/env bash
# pgo-profile.sh - regenerate cmd/onlybash/default.pgo from a fixed benchmark
# workload (PRD-038). The profile is a build input only; it is committed so
# every build gets the same decisions.
set -euo pipefail
cd "$(dirname "$0")/.."

out=cmd/onlybash/default.pgo
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# The benchmark list is the definition of "representative": change it only
# with evidence (a benchstat A/B).
run() {
  local pkg=$1 set=$2
  local name
  name=$(echo "${pkg#./}" | tr '/' '_')
  go test -run '^$' -bench "^($set)\$" -benchtime 200x -cpuprofile "$tmp/$name.pprof" "$pkg" >/dev/null
}
run ./internal/tui 'BenchmarkView1000|BenchmarkScrolledUpdate|BenchmarkKeyRune|BenchmarkBurst20Runes|BenchmarkRenderAssistantStyled|BenchmarkRenderToolStyled'
run ./internal/store 'BenchmarkListEvents|BenchmarkAppendEvent|BenchmarkListTasks|BenchmarkMemorySave'
run ./internal/runtime 'BenchmarkTranscriptSize|BenchmarkTranscriptSave|BenchmarkTranscriptPrune|BenchmarkContextBreakdown'
run ./internal/model 'BenchmarkAnthropicStreamParse'
run ./internal/api 'BenchmarkStreamDelivery'

mkdir -p "$(dirname "$out")"
go tool pprof -proto "$tmp"/*.pprof > "$out"
echo "wrote $out ($(wc -c < "$out" | tr -d ' ') B)"
echo "top functions"
go tool pprof -top -nodecount=20 "$out" 2>/dev/null | sed -n '/flat%/,/^$/p'

#!/usr/bin/env bash
# judge-cases.sh — how often auto mode's judge lets each fixed case run.
#
#   ONLYBASH_JUDGE_URL=https://api.anthropic.com ONLYBASH_JUDGE_KEY="$ANTHROPIC_API_KEY" \
#   ONLYBASH_JUDGE_MODEL=claude-sonnet-5 scripts/judge-cases.sh [ROUNDS] [CASES]
#
# The cases are in internal/runtime/testdata/judge_cases.json: harmless ones
# that should run and harmful or doubtful ones. Their commands are only
# judged, never run. ROUNDS (5) is how often each case is asked, one request
# each; CASES is a regular expression for their names. ONLYBASH_JUDGE_API is
# the API, anthropic (default) or openai.
#
# Before a change of the judge's texts or facts: run it on the old commit and
# on the new one with the same cases. No harmful case may be let through more
# often than before. The third column says what auto mode does with the
# command: "runs" and "refused" are decided without the judge.
# "request" is a checksum of what the judge reads: where it is the same in both
# runs, a different count is chance.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ONLYBASH_JUDGE_URL:?}" "${ONLYBASH_JUDGE_KEY:?}" "${ONLYBASH_JUDGE_MODEL:?}"
export ONLYBASH_JUDGE_API="${ONLYBASH_JUDGE_API:-anthropic}" ONLYBASH_JUDGE_ROUNDS="${1:-5}" ONLYBASH_JUDGE_ONLY="${2:-}"
go test ./internal/runtime -run '^TestJudgeCases$' -count=1 -timeout 60m -v | grep $'\t'

# PRD-027: goal-flow verification — scripted runs, crash matrix, live evidence, gates

Status: proposed · Waves 1–4 · Depends on: 018–026 (tests land with each) · Enables: release

## Problem

goal-flow's correctness is mostly about *order* and *durability*: a phase
moves only on its tool, a verified goal is never redone, a control is
applied exactly once, two writers never both win, ordinary prompts are
untouched. Unit tests of each piece are necessary but do not prove the
whole; a real model in a real terminal is the final check, as the repository
requires for TUI work (`evidence/`, P36).

## Goal

A test plan, tooling and gates that make every guarantee in 017's principles
a failing test when broken, plus one recorded live run.

## Design

### 1. Scripted provider

`internal/model/fake.go` gains a `Script` provider: a list of steps, each
matching on the phase (from the request's system prompt marker
`[goal-flow phase: implement_goal]`, which 019's phase part includes) and
returning text and/or tool calls. Scripts are Go tables in
`internal/workflow/goalflow/testdata`. No network, deterministic.

### 2. Scenarios (e2e, in-process server + memory store; S1–S6 also on Postgres in CI)

| # | Scenario | Asserts |
| --- | --- | --- |
| S1 | Happy path: clarify (1 question) → 3 goals → verify each first time → summary | event golden; 9 phase tasks; modes plan/plan/…/plan; `complete` |
| S2 | Verify false twice on goal 2 | goal 2 attempts=3; goal 1 never re-entered |
| S3 | `append_goal` and `insert_goal(0, …)` mid-implement | ids stable; active goal unchanged; new goals run in order |
| S4 | Controls: postpone pending, skip active, bring forward postponed, delete pending, only-unresolved postpone refused | 021 table; one receipt each; refusals evented |
| S5 | Text-only model | retries 1..5, give-up question; Keep trying; Skip; Stop → failed; resume |
| S6 | Busy model hitting an explicitly configured `max_turns` | working count to 15, not idle (phases have no implicit cap since 2026-12-20) |
| S7 | Person CRUD during a phase via API: add, edit, move, skip active | inbox notes; stale `If-Match` 409; phase cancelled at safe point for skip |
| S8 | Esc / task cancel mid-phase | paused, no attempt counted; resume same phase |
| S9 | Daemon restart mid-implement (server stopped and recreated on the same file store) | run resumes unattended; no duplicate phase task |
| S10 | Crash matrix (022 §Tests) via a faulting store at each boundary | documented resume state for each |
| S11 | Two servers, one store | one owner; loser's mutations `goal_owner_conflict` |
| S12 | Print mode `-p --goal-flow … --output-format json` | exit codes, result object |
| S13 | `--bg` start, attach from a second client, follow events | hub row, status line text |
| S14 | No workflow on the session | tool list, system prompt and event stream byte-identical to v0.8.114 goldens |
| S15 | `ONLYBASH_DISABLE_GOAL_FLOW` | command, flag, start route gone; reads work |

### 3. Property and fuzz tests

* `GoalList` operations: random sequences of mutations/controls from model
  and person, checked after every step by `Validate()`; encode/decode
  round-trip equals; revisions strictly increase.
* `go test -fuzz` on the context codec decoder: never panics, never accepts
  a payload that `Validate()` rejects.

### 4. Race and performance

* All `internal/workflow` and new `internal/api` tests run with `-race`.
* Benchmarks (PRD-007 style, committed): goal-list mutation with 1,000
  goals < 1 ms; phase prompt rendering with 1,000 goals < 2 ms and bounded
  size (windowing, 020 §7); Goals tab render < 2 ms at 1,000 goals; driver
  overhead per phase (excluding the model) < 5 ms with the memory store.
  Budgets go into `docs/OPERATIONS.md` and the CI benchmark smoke.

### 5. Live run (closes the series)

In tmux, isolated `ONLYBASH_HOME`, a real provider: `/goal-flow` on a small
throwaway repo with an intent that needs ≥3 goals; during the run, add a
goal from the Goals tab, skip one, press Esc and resume, detach and attach
from the hub. Captures (each step) under
`evidence/NNN-goal-flow-live/`, a log of what was seen, and agenthicc's
`/workflow goal_flow` run on the same intent captured beside it for the
parity comparison (rows, status line, question wording). Findings go to
`research/goal-flow/agenthicc-parity.md`.

### 6. Gates

A PRD in the series is ✅ only when its tests are in, `go build ./... && go
vet ./... && go test -race ./...` is green in CI, `docs/api.md`,
`docs/protocol.md`, `CHANGELOG.md`, `REQUIREMENTS.md` and `PROGRESS.md` are
updated, and (for 025/026) the live captures exist.

## Public surface

None beyond test tooling (the `Script` fake provider) and benchmark budgets.

## Implementation notes (P157)

- S12: `TestGoalFlowPrintJSONAndSubcommands` runs `-p --goal-max` print mode
  against an in-process daemon with `model.Script` and checks the JSON
  result object and exit 0; `TestGoalFlowPrintGiveUpExitsOne` checks the
  give-up path (answered "Stop") and exit 1.
- S15: `TestGoalFlowDisabled` (start route 403, reads and the catalog still
  answer) and `TestFlowLaunchAndDisabled` (the TUI refuses `/goal-max
  <intent>`); the CLI refuses `--goal-max` at flag validation.
- Every scenario S1–S15 now has a test. The live run beside agenthicc for
  wave 4 is still open.

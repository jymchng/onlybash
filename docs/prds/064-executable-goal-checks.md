# PRD-064: Executable goal checks and task-list import

Status: implemented · Wave: 2 · Depends on: 018-022 (shipped) · Enables: —

Research: [Kiro](../../research/kiro/README.md) (specs, task lists, candidate 3)

## Problem

1. **goal-max marks a goal verified on prose.** `verify_goal` requires only `satisfied` and a
   non-empty `evidence` text (`internal/workflow/goalflow/tools.go:244-253`), then sets
   `GoalVerified`. "All tests pass" is accepted whether or not a test ran.
2. **A person cannot say what "done" means in a form the program can test.** A goal has text but no
   command (`internal/workflow/goalflow/goals.go:47-59`).
3. **Task lists import badly.** `--goal-max-goals` takes one goal per line
   (`cmd/onlybash/cli_goalflow.go:73-97`). A Markdown list becomes goals named `- [ ] add tests`, and
   finished `- [x]` items are queued again.

## Goal

A goal may carry one shell command. While it does, the goal becomes verified only if that command
exits 0, run by OnlyBash under the session's own permissions. An existing Markdown task list can
start a run.

## Non-goals

- Checks for ordinary prompts, `/goal`, or any run that is not goal-max.
- Requiring checks, or asking the model to write them. Goals without one behave as today.
- Proving a goal is right. The model can still edit the tests that a check runs (see Security).
- Compatibility with Kiro's `tasks.md`. Its exact grammar was not confirmed.

## Design

### 1. Data

`Goal` gains two optional fields:

```json
"check": {"command": "go test ./internal/api", "timeout_seconds": 300, "source": "person"},
"check_result": {"outcome": "failed", "exit_code": 1, "output_tail": "…", "duration_ms": 5120,
                 "at": "2026-12-22T09:00:00Z", "failed": 2, "not_run": 0}
```

- `command`: 1 to 4,096 characters. `timeout_seconds`: 1 to 1,800, default 300. Out of range is
  rejected, never adjusted, as in [020](020-goal-list-model-and-crud.md).
- `source` is `person` or `model`, set by the code path and never read from input.
- `outcome` is `passed`, `failed` or `not_run`. `output_tail` is the last 4 KB of combined output.
- `failed` and `not_run` count consecutive results. A pass, a changed check or "Keep trying" resets
  them.

`ContextVersion` stays the same: both fields are optional, and old snapshots decode unchanged.

### 2. Who may set a check

| Actor | How | May change |
| --- | --- | --- |
| Person | `goal-max check`, API, `/goal-max check`, a goals file | any check on an unfinished goal, the active one included |
| Model | optional `check` in `finalize_goals` items, `append_goal` and `insert_goal` | nothing afterwards: it sets a check only on a goal it is creating |

No tool edits or removes a check, so a person's check is out of the model's reach. The model can
still skip or delete a goal with the existing controls, as today. When the goal has a person's
check, the receipt gains `had_person_check: true`, and the summary phase's input marks it "skipped
with the person's check not passed".

The new parameter's description is neutral: "Optional shell command that exits 0 when the goal is
met." Phase prompts are unchanged for goals without a check. For a goal that has one, the opening
message of the implement and verify phases adds `Check (person): <command>`.

### 3. Running it

`verify_goal(satisfied=true)` on a goal with a check:

1. Take the run lock, make today's validations, copy the goal ID and check, release the lock.
2. Run the command and wait.
3. Take the lock again and repeat the validations. If the phase, the active goal, a pending control
   or the check has changed, discard the result and answer `check_stale`.
4. Record `check_result` and act on it, in one save:

| Result | Verdict | Next |
| --- | --- | --- |
| Exit 0 | verified; evidence keeps the model's text plus a line with command, exit code and time | next goal |
| Other exit code | **not satisfied**, whatever the model said; evidence is the output tail | implement phase, through the existing `satisfied=false` path |
| 126, 127, timeout, refused by permissions, executor error | none: `check_not_run` with the reason | phase stays open |

`satisfied=false` does not run the check. Goals without one follow today's path exactly.

**The lock.** `transition` holds the run lock for its whole body and ignores its context
(`tools.go:82-111`). A command of several minutes there would block pause, cancel and every goal
edit. `verify_goal` therefore gets its own two-step form, and `transition` stays as it is for the
other tools. The guard gains `checking`, so a second `verify_goal` in the same round is refused.

**The runner.** Turn tools receive no run config and bypass the permission gate. `runtime.TurnTool`
gains an optional `CallExec func(ctx, args, run CommandRunner)`. `registerTurnTools`
(`internal/runtime/tools_turn.go:52`) supplies a runner that does what `bash` does
(`internal/runtime/tools_bash.go:72-90`): `permit` with class `permExec`, then `cfg.Executor.Exec` in
the project folder, with the check's timeout. Deny rules, permission mode, approval prompts and the
sandbox apply unchanged. The verify phase has no plan-mode ceiling
(`internal/workflow/goalflow/state.go:72`), so test commands can run.

**Cancel and crash.** Pausing or cancelling the run cancels the context and kills the command;
nothing is recorded. If the daemon dies mid-check, nothing was saved either, so the resumed verify
phase runs it again. Checks should be safe to repeat, and the docs say so.

### 4. When a check keeps failing

A wrong check would otherwise send a goal round for ever, because implement-verify rounds have no
cap today. After `goalFlow.maxPhaseAttempts` consecutive `failed` results (default 5), or 3
consecutive `not_run`, the run asks the existing give-up question
(`internal/workflow/goalflow/flow.go:406`):

> goal-max: the check for goal 3 failed 5 times (`go test ./internal/api`, exit 1). What should it do?

The answers stay Keep trying, Skip this goal, Stop and save the run. The person can correct the
check first with `goal-max check`. The third `not_run` ends the turn so that the question can be
asked. With nobody to answer, the run stops as resumable, as it does now.

### 5. Surfaces

- CLI: `onlybash goal-max check RUN_ID N [--timeout SECONDS] -- COMMAND`, and
  `goal-max check RUN_ID N --clear`. Everything after `--` is one shell command; several arguments
  are shell-quoted and joined. `goal-max show` prints the check, its source and last outcome.
- TUI: `/goal-max check <N> <command>` and `/goal-max check <N> clear`. The Goals tab shows the
  command and `passed`, `failed (exit 1)` or `not run`.
- API: `PUT` and `DELETE /v1/workflow-runs/{run_id}/goals/{goal_id}/check`, with `If-Match` like the
  other goal writes. `POST …/goals` accepts `check`. In `POST …/workflows`, each `goals` item may be
  a string or `{text, check}`.
- Receipts: operation `check_set` or `check_cleared`. Events: `goal.check_started` and
  `goal.check_finished` with goal ID, source, outcome, exit code and duration. The command and
  output are bounded like other event text.

### 6. Markdown task lists

`--goal-max-goals FILE` treats a file as a task list **only if** a line outside a code fence matches
`^\s*[-*+] \[[ xX]\] `. Any other file is read exactly as today, including plain `- item` lines.

| In a task list | Becomes |
| --- | --- |
| `- [ ] text` at the top level | a goal |
| `- [x] text` | not imported |
| Open item nested under an open item | an indented line in the parent's text |
| Open item nested under a finished item | its own goal, so it is not lost |
| Indented text under an item | more of that goal's text |
| Item ending in ``(check: `cmd`)`` | the goal with that check, source `person` |
| Headings, prose, code fences | ignored |

A nested item's check cannot be merged into its parent, so it is an error naming the line. A file
with no open items is an error too. Before starting, stderr gets one line, such as
`goal-max: 7 goals, 3 with checks; skipped 4 done items and 12 other lines`, followed by each check
command. The file is read once and never written.

## Alternatives

- **On failure, keep the verify phase open and return an error.** The model could retry within one
  turn without limit, and the failure would not reach the implement phase. Rejected.
- **Check when `goal_implemented` is called.** Saves a phase, but skips the independent look that
  the verify phase exists for.
- **Trust the model to run the command itself.** That is today's behaviour.
- **Require the check to fail before work starts.** Catches checks that test nothing, but is wrong
  for "keep this working" goals. Later, as an option.
- **Several checks per goal.** `a && b` in one command covers it.

## Compatibility

- Goals without checks produce the same tool results, prompts, events and snapshots. The three
  goal-creating tools gain one optional parameter in their schemas.
- The only change for existing files: one that contains `- [ ]` lines was imported literally before.
- API clients that send string goals are unaffected.
- **Downgrade:** an older binary ignores the new fields and drops them on its next save, so its
  goals verify on prose again. The release notes say so.

## Security

- A check has the same power as a `bash` call in the session, no more: same rules, mode, prompts and
  sandbox. In plan or manual mode it can be refused or prompt.
- A goals file from someone else's repository can carry commands. They are printed at start and pass
  through the same gate, but in auto mode ordinary commands run without a prompt. The docs say to
  read such a file first.
- **What a pass means.** The command cannot be changed by the model; what it runs can be. An agent
  that edits a test can make it pass. The Goals tab says "check passed", and a model's own check is
  labelled `model`, so nobody mistakes it for the person's.
- Check output reaches the model as tool output, as `bash` output does.

## Tests

All use the fake provider and a fake runner unless noted.

| ID | Test | Where |
| --- | --- | --- |
| S64-1 | Exit 0 verifies; exit 1 returns to implement with the output tail, then a fix passes | `internal/workflow/goalflow/checks_test.go` |
| S64-2 | 126, 127, timeout, refusal and executor error give `check_not_run` and no verdict | same |
| S64-3 | Goals can be listed and edited, and the run paused, while a check is running | same |
| S64-4 | A skip, or a changed check, during the run gives `check_stale` and records nothing | same |
| S64-5 | 5 failures and 3 not-run each ask the give-up question; Keep trying resets the counts | same |
| S64-6 | No tool changes a person's check; input with a `source` field is refused | same |
| S64-7 | A failed save after the check rolls back; a restored run runs the check again | same |
| S64-8 | A pre-064 snapshot decodes; without checks, prompts, results and events equal a golden run | same |
| S64-9 | The real runner obeys a deny rule, manual mode and the timeout, and stops on cancel | `internal/runtime/tools_turn_test.go` |
| S64-10 | `PUT` and `DELETE` need `If-Match`; stale is refused; string and object goals both start a run | `internal/server/workflow_api_test.go` |
| S64-11 | Parser table: nesting, `[X]`, `*` and `+`, CRLF, fences, checks, a plain `- item` file unchanged | `cmd/onlybash/cli_goalflow_test.go` |
| S64-12 | `goal-max check` quoting and `--clear`; the Goals tab shows source and outcome | same, `internal/tui/goalflow_test.go` |

## Acceptance

- With a person's check of `false`, no sequence of model calls makes that goal `verified`.
- A check of `sleep 60` does not delay `goal-max pause` by more than one second.
- A run without checks gives the same golden event list before and after this change.
- `go test -race ./internal/workflow/... ./internal/runtime ./internal/server ./cmd/onlybash` passes
  offline.

## Rollout

One PR in three commits: the model, `CallExec` and the two-step `verify_goal` (S64-1 to 9); API, CLI
and TUI; then the Markdown import, which is independent and can ship first. Docs: `reference.md`,
`tui.md`, `api.md`, and the tool row in `prompts.md`.

**Later:** must-fail-first; a final check for the whole run; writing `[x]` back to the file; import
of other tools' task formats once their grammar is confirmed.

## Implementation notes

Shipped as designed: the check in the goal (`internal/workflow/goalflow/checks.go`), the two-step
`verify_goal`, `TurnTool.CallExec` with a runner that uses `permit` and the executor as `bash` does,
the CLI, TUI and API surfaces, and the task-list import (`cmd/onlybash/tasklist.go`).

Deviations and decisions:

- **Pause stops the check, not the turn's task.** `Pause` let the phase turn finish before; it now
  also interrupts a running check (`workflow.Interrupter`). `verify_goal` then ends the turn, and no
  attempt is counted.
- **`goal.check_started` is not derived from a save**, because nothing is saved when a check starts.
  Instances may now publish events of their own (`workflow.Emitter`). A stopped or stale check has a
  start event and no finish event.
- `check_result` has a `reason` for `not_run`. A failed result does not reset the `not_run` count
  or the reverse, so alternating between them cannot avoid the question.
- "Keep trying" for a check is not limited to three answers: each round needs a person's answer.
  Resuming a run that stopped on the question starts the counts afresh.
- The model's `check` is a string, always with the default timeout. A `source` field in a
  `finalize_goals` item, ignored before, is refused.
- Commands with control characters other than newline and tab are refused, and output is stored
  without escape sequences, since both are shown in terminals.
- `BASH_MAX_TIMEOUT_MS` caps a check's timeout, as it caps a `bash` call's.
- `list_goals` shows a goal's check, so that a person's change is visible to the running turn.
- Global flags after `--` are no longer taken from a CLI command (`-- go test --json`).

**Known limit.** The goal tools cannot touch a person's check, but the model's shell runs as the same
user as the CLI. In auto mode a command that contains `goal-max check` or the check's API path is
treated as sensitive and refused; that catches the obvious route, not a determined one, and bypass
mode has no such guard. Closing it needs the daemon to tell the agent's requests from the person's.

Cut: showing checks in the print-mode JSON result; `goal-max add --check`.

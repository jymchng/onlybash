# PRD-023: Phase attempts, reminders, giving up, pause, resume and cancel

Status: implemented (wave 2, experimental) · Wave 2 · Depends on: 019 (022 for persistence) · Enables: 024–027

## Problem

A phase can end without its transition tool for two different reasons:

* the model **only talked** (no tool ran): it forgot the tool, and a short
  reminder fixes it;
* the model **was working** (tools ran) and the turn ended without the
  transition tool (for example an explicitly configured `max_turns`):
  it should just continue, and that must not use up the small budget meant
  for the first case. (Since 2026-12-20 phases have no implicit `max_turns`.)

agenthicc (PRD-275 there) counts the two separately, observes them from
runtime events rather than the model's account, reminds the model
differently in each case, and when a budget runs out asks the person *Keep
trying / Skip this goal / Stop and save* — or stops when nobody is watching.
Without this, goal-flow either loops forever on a confused model or gives up
on a busy one.

## Goal

A per-phase-visit attempt budget with agenthicc's rules, a give-up question
through the existing question UI, and run-level pause/resume/cancel that
compose with Esc, cancellation and budgets.

## Design

### 1. Attempt state (persisted in the run, 022)

```go
type AttemptState struct {
    Phase      string `json:"phase"`
    GoalID     string `json:"goal_id,omitempty"`
    Idle       int    `json:"idle"`        // attempts in which no tool ran
    Working    int    `json:"working"`     // attempts in which a tool ran
    IdleLimit  int    `json:"idle_limit"`  // default 5, max 20 (settings goalFlow.maxPhaseAttempts)
    Continues  int    `json:"continues"`   // "Keep trying" answers for this phase+goal, max 3
    LastWorked bool   `json:"last_worked"`
}
// working limit = 3 × IdleLimit (15 by default)
```

The state resets on entering a different phase or goal; it survives a daemon
restart, so a restart does not refill the budget (agenthicc's
`phase_counter` lesson).

### 2. Classifying an attempt

When a phase task ends without a recorded transition, the driver counts the
task's `tool.completed` events (from the store, not from text) excluding
the workflow's own read-only tools (`list_goals`): ≥1 → working, 0 →
idle. A task that ended `FAILED` (provider error after the provider's own
retries) counts as idle and its error is kept for the give-up reason. A task
`CANCELLED` by the person does **not** count: it pauses the run (§5).

### 3. Retrying

The next attempt is a new phase task on the same session whose `Input` is the
reminder:

* after a working attempt: `Continue the work. Call goal_implemented(summary,
  files) when this phase is complete.`
* after an idle attempt: `You have not called goal_implemented(summary,
  files). If the work is done, call it now; if it is not, continue the work
  and call it when it is.`

and the driver emits `workflow.phase_retry` (024), which the TUI shows as
`⟳ implement · retry 2 of 5 · the turn ended before goal_implemented was
called` (idle) or `⟳ implement · continuing (3 of 15)` (working). The
status line shows `attempt 2 of 5`.

### 4. Giving up

When `Idle ≥ IdleLimit` or `Working ≥ 3 × IdleLimit`:

* **reason** (agenthicc's wording): `implement phase ended 5 times without
  calling goal_implemented()` or `implement phase kept working for 15
  attempts without calling goal_implemented()`, plus the progress line
  `goals: 3 verified, 1 active, 2 pending`;
* if the session has a person to ask (an `Ask` that reaches a client, the
  same rule `ask_user_question` uses) and `Continues < 3`, ask through
  `core.Question` (header `Goal-flow`):

  ```
  goal-flow: implement phase ended 5 times without calling
  goal_implemented() (goals: 3 verified, 1 active, 2 pending).
  What should it do?
    › Keep trying            re-enter this phase with a fresh budget
      Skip this goal         mark it skipped and go on   (implement/verify only)
      Stop and save the run  pause it; resume later
  ```

* **Keep trying** → `Continues++`, reset `Idle`/`Working`, same phase.
* **Skip this goal** → the 021 skip of the active goal with reason
  "Skipped by the person after the phase gave up.", finalised at once.
* **Stop**, no answer, a typed answer that is none of these, a background
  session with nobody attached past the question timeout, or `-p` print
  mode → the state machine goes to `failed`; the run is saved as
  `failed` with `pause_reason: gave_up` and `fail_reason`. It stays
  resumable (`/goal-flow resume`), which starts the phase with a fresh
  budget.

### 5. Pause, resume, cancel

| Trigger | Effect |
| --- | --- |
| Esc / ctrl+c on a running phase turn (TUI), `POST /v1/tasks/{id}/cancel` | the phase task is cancelled as any task is; the run becomes `paused` (`cancelled`); no attempt counted; the TUI says `Goal-flow paused · /goal-flow resume to continue` |
| `/goal-flow pause`, `POST …/workflows/{id}/pause` | the running phase task finishes its current turn round, then the run is `paused` (`person`) before the next phase starts — pausing never kills work mid-tool |
| `/goal-flow resume`, `POST …/resume`, sending a message to a paused run's session | `running`; the message (if any) runs first as an ordinary task with phase tools (018 §3), then the loop continues |
| `/goal-flow cancel`, `POST …/cancel` | the running phase task is cancelled; run `cancelled` (terminal); the goal list stays readable |
| run budget exceeded (018 §3) | `paused` (`budget`) with the totals; resume after raising the budget |
| provider rate limit (429 after retries) | `paused` (`rate_limited`), like `/goal`'s `pauseGoalAfterFailure`; resume retries the phase without counting an attempt |

## Public surface

Settings `goalFlow.maxPhaseAttempts` (026); events `workflow.phase_retry`,
`workflow.paused`, `workflow.resumed`, `workflow.gave_up` (024); routes in 024.

## Tests

* Scripted provider: 5 text-only turns → give-up question; "Keep trying" →
  fresh budget; 4th exhaustion in the same phase+goal → no question, failed.
* Working turns (tool call each turn, never the transition) hit 15 before
  giving up; idle and working counts are independent.
* Reminder text differs after idle vs working attempts.
* Restart mid-budget keeps the counts.
* Esc on a phase task → paused, no attempt counted; resume re-enters the
  same phase with the same counts.
* No person (print mode) → failed with the documented reason; resume works.
* "Skip this goal" in clarify is not offered.

## Implementation notes (wave 2, v0.8.121)

* The give-up question is an approval question on the last phase task
  (`Host.Ask`), so any client that answers `ask_user_question` answers it.
  If nobody answers within 15 minutes, the question expires and the run
  stops (failed, resumable).
* Pausing (`Driver.Pause`) lets the running phase task finish. Its outcome
  is recorded and no next phase starts.
* A 429 or "rate limit" failure pauses as `rate_limited` without counting
  an attempt. Run budgets wait for the settings in 026.

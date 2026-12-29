# PRD-018: Workflow driver substrate — phases as tasks, per-task tools, tool-ended turns

Status: implemented (wave 1, experimental) · Wave 1 · Depends on: — · Enables: 019–027

## Problem

agenthicc's goal_flow runs on a `run_phase()` primitive: one agent turn with
a phase prompt, extra phase-local tools, a turn limit, an optional mode and
model, sharing the session's conversation; afterwards the runner checks
whether its transition tool fired. OnlyBash has no such primitive. A task is
one user prompt run to its final answer; the tool set is fixed by
`EngineImpl.buildTools` (`runtime/tools.go:230`) from settings and task
metadata; nothing outside the runtime can add a tool for one task, and only
`finish` and `structured_output` end a turn by tool call
(`runtime/loop.go:509-524`). `/goal` drives turns from the TUI
(`tui/goal.go`), so its loop dies with the client.

## Goal

A small, generic substrate, owned by the daemon, on which goal-flow (019) and
any later workflow run:

1. a **phase** is one ordinary task on the session, so it shares the
   session's transcript, permission mode, approvals, budgets, events, hub
   rows and resume exactly as a typed prompt does;
2. a phase can carry **extra tools** implemented by the driver, and some of
   them **end the turn** when they succeed;
3. a **driver** in `internal/workflow`, started by `internal/server`, runs
   phase after phase until the workflow says stop, and keeps running when no
   client is attached.

The runtime stays workflow-agnostic: it learns about "extra tools" and
"turn-ending tools", never about goals or phases.

## Non-goals

The goal-flow states and tools (019), persistence (022), API (024). A
general workflow authoring language or plug-in loader: workflows are Go code
registered in `internal/workflow`, goal-flow being the first.

## Design

### 1. Runtime hooks (generic)

```go
// runtime.Config
// TurnTools are offered beside the built-in tools for this run only. They
// are implemented by the caller (the server's workflow driver). A built-in
// with the same name wins, as with ExternalTools.
TurnTools []TurnTool

type TurnTool struct {
    Schema model.ToolSchema
    // Call runs the tool; data becomes the result object for the model.
    Call func(ctx context.Context, args json.RawMessage) (data map[string]any, isError bool)
    // EndsTurn: when Call succeeds (isError false) the run completes after
    // this tool round, as finish does. Later calls in the same round are
    // not run; each gets a result saying so, so the transcript keeps one
    // result per call.
    EndsTurn bool
    // EndsTurnIf, when set, decides per call instead of EndsTurn: the run
    // completes after this round when it returns true for the result data
    // (021: a control of the active goal ends the turn, others do not).
    EndsTurnIf func(data map[string]any) bool
    // Pinned tools are listed first, as finish and structured_output are.
    Pinned bool
}
```

* `buildTools` registers `TurnTools` after external tools and before the
  deny/`--tools` filters. Deny rules and `--tools` **do not** remove a turn
  tool: the driver offered it on purpose, and removing a transition tool
  would make the phase unfinishable. (`keepTools` already exempts `finish`
  and `structured_output`; turn tools join that list.)
* In `Run`, a successful `EndsTurn` call is handled like `finish`: record its
  result, save the transcript, checkpoint `completed`, transition the task
  `COMPLETED` with `Output` = the tool's `data["message"]`, and emit
  `task.completed` with `ended_by_tool: <name>`.
* A turn tool call goes through the same `runToolCall` path (events
  `tool.started`/`tool.completed`, output caps, cancellation), but **not**
  through the permission gate: it touches only workflow state the driver
  owns, as `todo_write` does.
* Nothing else changes. A run with no `TurnTools` behaves byte-identically
  (027 golden test).

### 2. Phase = task

The driver submits each phase as a task on the workflow's session through the
same internal path as `POST /v1/sessions/{id}/tasks` (no HTTP hop), with:

| Field / metadata | Value |
| --- | --- |
| `Input` | the phase's opening message (019) or a retry reminder (023) |
| `workflow_run_id` | `wfr_…` (new prefix `core.PrefixWorkflowRun`) |
| `workflow_phase` | e.g. `implement_goal` |
| `workflow_attempt` | 1-based attempt within this phase visit |
| `append_system_prompt` | the workflow's stable contract + phase prompt (stable part first, for prompt caching) |
| `execution.permission_mode` | the phase's mode, **narrowed**: `min(session mode, phase mode)` on the order `plan < dontAsk < manual < acceptEdits < auto < bypassPermissions` (dontAsk moved down with card #501: it refuses what manual asks about) |
| `model` (task model override) | per-phase override from settings, if any (026) |
| `execution` | the agent/session execution limits, unchanged; phases set no turn cap of their own (updated 2026-12-20) |

`TurnTools` cannot travel in metadata (they are Go closures), so the
executor asks the driver for them: `Executor` gets an optional
`TurnToolProvider` (injected like `Delegator`/`Messenger`):

```go
type TurnToolProvider interface {
    // TurnTools returns the tools for task t, or nil when t is not a
    // workflow phase (the common case: one map lookup).
    TurnTools(t *core.Task) []runtime.TurnTool
}
```

The phase task's metadata also makes the executor attach the driver's
`Ask` (so CLARIFY can use `ask_user_question` in a background session: the
question waits in the hub as any background question does).

### 3. The driver

```go
package workflow

type Workflow interface {
    Name() string                                    // "goal_flow"
    // Start validates the intent and returns the initial state.
    Start(intent string, opts StartOptions) (State, error)
    // Phase describes what to run for state s: prompt, tools, limits.
    Phase(s State) (PhaseSpec, error)
    // After is called when a phase task ends (any outcome) and returns the
    // next state, or a terminal one. It sees only what the phase's tools
    // recorded and the task's outcome, never the assistant text.
    After(s State, outcome PhaseOutcome) (State, error)
}

type Driver struct { /* store, executor submit func, clock, registry */ }

func (d *Driver) Start(ctx, sessionID, workflow, intent string, opts) (*core.WorkflowRun, error)
func (d *Driver) Pause(ctx, runID, reason string) error
func (d *Driver) Resume(ctx, runID string) error
func (d *Driver) Cancel(ctx, runID string) error
```

* One driver goroutine per active run, owned by `server.Server`, started on
  `Start`/`Resume` and on daemon start for runs left `running` (022).
* Loop: `Phase(state)` → submit the phase task → wait for its terminal state
  through the store's task watch (the same `WaitEvents` push path PRD-002
  added) → build `PhaseOutcome{TaskState, Error, Transition *Recorded,
  ToolsRan int, Cancelled bool}` → `After` → persist state (022) → emit
  `workflow.phase` (024) → repeat until terminal.
* **At most one active workflow run per session.** `Start` on a session with
  one is `409 conflict` (`workflow_run_active`).
* **A person's message wins.** If the person submits a prompt on the
  session while a phase task runs, it is delivered into the running turn
  through the existing inbox (`Shells.TakeUserMessages`), as today. If no
  phase task is running (between phases, or paused), the prompt runs as an
  ordinary task *with the phase's tools still offered*, and the driver waits
  for it before submitting the next phase; a transition tool the model calls
  in that task counts. This keeps "the person can always steer" without a
  second conversation.
* **Cancellation.** Cancelling the phase task (Esc in the TUI,
  `POST /v1/tasks/{id}/cancel`) pauses the run (`paused`, reason
  `cancelled`); it does not end it. `Cancel` on the run ends it (`cancelled`).
* **Budgets.** The run carries optional totals (tokens, cost, wall time)
  checked before each phase; a phase task's own budget is the session's.
  Exceeding a run budget pauses the run with reason `budget`.

### 4. Where the code lives

| Concern | File |
| --- | --- |
| `TurnTool`, `Config.TurnTools`, turn ending | `internal/runtime/runtime.go`, `tools.go`, `loop.go` |
| `TurnToolProvider` wiring, phase metadata | `internal/server/executor.go`, `executor_mode.go` |
| `Workflow`, `Driver`, registry, narrowing | `internal/workflow/` (new; depends on `core`, `store`, `runtime` types only) |
| `WorkflowRun` type, prefix, states | `internal/core/types.go`, `id.go` |
| Server assembly | `internal/server/server.go` |

`WorkflowRun` has its own small state machine validated in `core`
(`WorkflowRunState.TransitionTo`): `running → paused | completed | failed |
cancelled`, `paused → running | cancelled`. `failed` is resumable (it is a
paused run whose reason is a failure), matching agenthicc where a run that
gave up is saved, not lost.

## Public surface

New runtime and server types above. No HTTP change in this PRD (024). Task
metadata keys `workflow_run_id`, `workflow_phase`, `workflow_attempt` are
documented in `docs/api.md` as read-only labels clients may show.

## Compatibility

* No `TurnTools`, no `workflow_*` metadata → no behaviour change.
* Claude Code parity is unaffected: Claude Code has no workflow runs; the
  `/goal` loop keeps working as today.
* Older TUIs see phase tasks as ordinary tasks with an `append_system_prompt`
  they never show.

## Tests

* `runtime`: a fake provider calls a turn tool with `EndsTurn` → run
  completes after that round, later calls in the round get "not run" results,
  `ended_by_tool` set; failing turn tool (isError) does not end the turn;
  deny rule and `--tools none` keep turn tools; no turn tools → golden
  identical tool list and prompt.
* `workflow`: a two-phase toy workflow with an in-memory store runs both
  phases, phase tasks carry the metadata, the session's transcript holds both
  turns, a person's prompt between phases runs with phase tools, pause on
  cancel, one active run per session, narrowing table.
* `-race` on concurrent `Start` for the same session (exactly one wins).

## Risks

* **A turn tool shadowing a built-in.** Built-ins win; driver tool names
  are checked against the built-in set at registration and fail the test
  suite on collision.
* **A model that loops on tool calls without transitioning** uses up its
  `max_turns`; 023 counts that as a working attempt.

## Implementation notes (wave 1, v0.8.120)

* `runtime.TurnTool`, `Config.TurnTools` and `Config.ModeCeiling` are in
  `internal/runtime/tools_turn.go`. Turn tools are registered after the deny
  and `--tools` filters. Names of built-ins (offered or not) are refused.
* The ceiling travels as task metadata `workflow_mode_ceiling`. The server
  narrows with it, both for the sandbox (`runPermissionMode`) and in the
  runtime. Under a ceiling the plan reminder and `exit_plan_mode` are left
  out: the phase prompt states the task, and leaving plan is not the model's
  call.
* **Updated 2026-12-21:** a mode the person changes while the run is active
  (`PATCH /v1/sessions/{id}`, shift+tab) overrides the ceiling for that run's
  phases. A mode set before the run starts still respects it, and starting a
  new run clears the override.
* Phase tasks carry `interactive: true`, so `ask_user_question` is offered.
  With nobody attached, the question waits in the hub.
* The driver learns of a task's end from the executor (`TaskEnded`) and, as a
  fallback, by polling the store every 2 s.
* A transition recorded by a person's prompt while the run is paused is
  applied, but the run stays paused until resumed.
* Runs live in the driver's memory in wave 1 (`Options.Save` is the hook
  022 fills). Run budgets (§3) and per-phase models wait for 023 and 026.

# PRD-022: Workflow persistence, single owner, durable boundaries and resume

Status: implemented (wave 2, experimental) · Wave 2 · Depends on: 019, 020 · Enables: 021, 023–027

## Problem

A goal-flow run lasts hours and dozens of phase tasks. agenthicc checkpoints
at every phase entry, makes a verified goal the strongest boundary (the
cursor moves on before the save, so a resume never repeats a verified goal's
side effects), refuses mutations when the run claim is lost, and decodes its
checkpoint strictly. OnlyBash persists tasks, events and runtime checkpoints
(`store`), but nothing for a workflow: a daemon restart mid-run would leave a
session with a half-finished plan nobody drives.

## Goal

Workflow runs are store records with CAS, a single owner, explicit durable
boundaries, a strict versioned codec, and resume — on all three store
backends (memory, the daemon's file autosave, Postgres).

## Design

### 1. Record

```go
type WorkflowRun struct {
    ID          string           `json:"workflow_run_id"` // wfr_…
    SessionID   string           `json:"session_id"`
    Workflow    string           `json:"workflow"`        // "goal_flow"
    State       WorkflowRunState `json:"state"`           // running|paused|completed|failed|cancelled (018)
    PauseReason string           `json:"pause_reason,omitempty"` // person|cancelled|gave_up|budget|error|daemon_stopped
    Phase       string           `json:"phase"`           // goal-flow State (019)
    PhaseIter   int              `json:"phase_iteration"`
    PhaseTaskID string           `json:"phase_task_id,omitempty"` // the running phase task
    Attempt     AttemptState     `json:"attempt"`         // 023
    Context     json.RawMessage  `json:"context"`         // workflow-owned, versioned (§4)
    Owner       string           `json:"owner,omitempty"` // daemon instance id
    LeaseExpiry time.Time        `json:"lease_expiry"`
    Budget      RunBudget        `json:"budget"`
    Usage       RunUsage         `json:"usage"`           // tokens, cost, phases, elapsed
    Version     int64            `json:"version"`         // CAS
    CreatedAt, UpdatedAt time.Time
}
```

### 2. Store interface

```go
type WorkflowStore interface {
    CreateWorkflowRun(ctx, *core.WorkflowRun) error
    GetWorkflowRun(ctx, id string) (*core.WorkflowRun, error)
    // UpdateWorkflowRun applies only if the stored Version equals expected.
    UpdateWorkflowRun(ctx, *core.WorkflowRun, expectedVersion int64) error
    ListWorkflowRuns(ctx, WorkflowRunFilter) ([]*core.WorkflowRun, error) // by session, state, workflow
    // ActiveWorkflowRun returns the session's non-terminal run, or ErrNotFound.
    ActiveWorkflowRun(ctx, sessionID string) (*core.WorkflowRun, error)
}
```

Added to `store.Store`. Memory (`store/memory.go`): a map plus a per-session index. File
autosave (`store/memory_persist.go`, PRD-003): runs are part of the incremental snapshot. Postgres (`store/postgres.go`):
table `workflow_runs`, added to the idempotent `schema` DDL applied on open, with a partial unique index on `(session_id) WHERE
state IN ('running','paused')`, which enforces *one active run per session*
in the database (018). `PurgeSession` deletes the session's runs.

### 3. Ownership

* The driver claims a run by CAS: `Owner = <daemon instance id>`,
  `LeaseExpiry = now + 30s`, renewed every 10s by the driver goroutine.
* Every write (phase advance, goal mutation, control) is a CAS on
  `Version` **and** checks `Owner == me && now < LeaseExpiry`. A lost
  claim makes mutations answer `goal_owner_conflict` and stops the driver
  goroutine without writing — agenthicc's `claim_owner` check.
* On daemon start, runs in `running` with an expired lease are reclaimed
  and resumed (§6). A run whose lease is still live belongs to another
  daemon (Postgres deployments) and is left alone.
* A clean daemon shutdown pauses its runs with reason `daemon_stopped`
  after the running phase task's own shutdown handling, and the next start
  resumes them automatically unless the person paused them.

### 4. Durable boundaries

| Boundary | What is saved, in one CAS |
| --- | --- |
| Run start | record with phase `clarify` (or the start phase), context v1 |
| Phase entry | phase, iteration, attempt, `PhaseTaskID` — before the task is submitted, with the task id pre-allocated, so a crash cannot submit a phase twice (the submit is idempotent on `workflow_run_id + phase_iteration + attempt` as the task idempotency key) |
| Transition recorded | the tool's recorded data (notes, goals, summary, evidence) **together with** the next phase — the transition tool's persist *is* the boundary, so a crash after the tool answered cannot lose it |
| Goal verified | status `verified`, cursor moved to the next goal (or none), phase set to `implement_goal`/`summarize` — the next resume can never re-enter the verified goal |
| Goal mutation / control | 020 §4, 021 §3 |
| Pause / resume / cancel / complete | state, reason, usage |

### 5. Codec

`Context` is `{"version": 1, …}` written by `goalflow`. Decoding is strict
and fails closed, as agenthicc's: unknown version, unknown state or status,
duplicate or empty ids, an active id naming a terminal/postponed goal, more
than one control request, a request not on the active goal or whose phase
differs from the run's phase, receipts with non-increasing revisions or
unknown ids, a receipt revision above the list revision, oversize texts —
each is an error naming the field. A run that fails to decode is set
`failed` with `pause_reason: error` and the decode error, never "repaired"
and never restarted at `clarify`. Version bumps add a migration function
and a golden fixture per old version.

### 6. Resume

`Driver.Resume(runID)` (API 024, TUI 025, daemon start §3):

1. claim the run; decode; `Validate()`;
2. if `PhaseTaskID` names a task that is still `RUNNING` in this daemon,
   reattach and wait for it; if it is `COMPLETED`, run `After` on its
   recorded outcome (the transition was saved with it, §4); if it is
   `FAILED`/`CANCELLED` or unknown (daemon died), count it as an attempt
   (023) and re-enter the phase;
3. finalise a pending active control (021 §3) before anything else;
4. continue the loop.

The session's transcript is the conversation the phases shared; resume
reuses it (no history is replayed or rebuilt from the run record). A
session compacted meanwhile is fine: the phase prompt carries everything
the driver needs.

## Public surface

`WorkflowStore`, `core.WorkflowRun`, `WorkflowRunState` and its
`TransitionTo`; the `workflow_runs` table in the Postgres `schema` DDL; `docs/api.md`
documents the run record (024).

## Tests

* Store contract test run against memory, file autosave and Postgres (as
  `memory_test.go`/`postgres_test.go` do for tasks): CAS conflicts, one active run per session,
  purge.
* Crash matrix with a store that fails on the Nth write: after start, after
  phase entry before submit, after transition persist, after verify persist,
  after control request — each resumes to the documented state with no
  duplicated phase task and no re-verified goal.
* Two drivers (two servers, one store) race for one run: exactly one owns
  it; the loser's mutations answer `goal_owner_conflict`.
* Codec: a fixture per invariant violation fails with the field named;
  round-trip property test (encode → decode → deep-equal).
* Daemon restart with a running run (e2e, 027): the run continues without a
  person.

## Implementation notes (wave 2, v0.8.121)

* The store methods are as specified. The Postgres partial unique index also
  covers `failed`, because a failed run is resumable and therefore still
  "active" for the one-run-per-session rule.
* The attempt state lives in the goal-flow context (`context.attempts`)
  rather than in a separate run field. It is saved with every change, so a
  restart keeps the counts.
* The driver saves under the run lock, and the instance's tools take the
  same lock (`Instance.Bind`), so a tool's save and the driver's never
  interleave.
* Resume (§6) uses `phase_task_iteration`. When the context's iteration
  moved past it, the transition was saved with the task. A task that was
  never created is submitted afresh. A task whose daemon died counts as an
  attempt, unless the run was paused by a clean stop.
* S10 is covered by targeted tests (phase entry, transition save with
  rollback, the verified boundary, control finalisation exactly once,
  restart) rather than by a store that faults on every Nth write.

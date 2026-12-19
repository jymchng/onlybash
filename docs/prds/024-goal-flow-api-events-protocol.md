# PRD-024: goal-flow HTTP API, events and protocol

Status: proposed · Wave 3 · Depends on: 019–023 · Enables: 025, 026, 027

## Problem

OnlyBash's clients — the TUI, `onlybash -p`, the agents hub, the control
socket, other OnlyBash sessions — all talk to the daemon over the Agent API
(`docs/api.md`) and follow it through events (SSE, `WaitEvents`). A
workflow run that only the daemon can see would be undriveable from a
second terminal and invisible in the hub.

## Goal

Routes to start, inspect, control and resume runs and to do person-side goal
CRUD; events for every state change, each emitted after its persist; client
methods; documented in `docs/api.md` and, for the AMP side, `docs/protocol.md`.

## Design

### 1. Routes

All under the session, JSON, errors in the existing error model, every
mutating route idempotent (`Idempotency-Key`) or CAS (`If-Match`).

| Method & path | Body / query | Result |
| --- | --- | --- |
| `GET /v1/workflows` | — | registered workflows: `[{name: "goal_flow", description, phases: [...]}]` |
| `POST /v1/sessions/{sid}/workflows` | `{workflow: "goal_flow", intent, goals?: [string], skip_clarify?: bool, budget?: {...}}` | `201` run record; `409 workflow_run_active`; `400` on empty intent |
| `GET /v1/sessions/{sid}/workflows` | `?state=` | the session's runs, newest first |
| `GET /v1/workflow-runs/{rid}` | — | run record with the decoded goal-flow context (goal list, notes, summary, usage) |
| `POST /v1/workflow-runs/{rid}/pause` | `{reason?}` | `202`; paused at the next boundary (023 §5) |
| `POST /v1/workflow-runs/{rid}/resume` | — | `202`; `409` if terminal-not-resumable (`completed`, `cancelled`) |
| `POST /v1/workflow-runs/{rid}/cancel` | — | `202` |
| `GET /v1/workflow-runs/{rid}/goals` | — | `{revision, active_goal_id, goals: [...], receipts?: bool}` |
| `POST /v1/workflow-runs/{rid}/goals` | `{text, index?}` + `If-Match` | `201` goal; 020 rejections as `400`/`409` with `error_code` |
| `PATCH /v1/workflow-runs/{rid}/goals/{gid}` | `{text}` + `If-Match` | edit pending/postponed text |
| `POST /v1/workflow-runs/{rid}/goals/{gid}/move` | `{index}` + `If-Match` | reorder |
| `POST /v1/workflow-runs/{rid}/goals/{gid}/{postpone,skip,delete,bring_forward}` | `{reason}` + `If-Match` | 021 semantics |

`ETag: <revision>` on every goal-list response. Read routes are allowed to
any client with access to the session; write routes need the same
permission as submitting a task to the session.

### 2. Events

Appended to the session's event stream (so existing SSE/`WaitEvents`
followers see them in order with the phase tasks' own events). Every
payload carries `workflow_run_id`, `workflow`, and `revision` where a goal
list is involved. Payloads are bounded (texts ≤ 512 chars in events; full
texts via `GET`).

| Event | When | Payload (besides the common fields) |
| --- | --- | --- |
| `workflow.started` | run created | `intent`, `start_phase` |
| `workflow.phase` | a phase task is submitted | `phase`, `phase_iteration`, `attempt`, `attempt_limit`, `task_id`, `goal_id?`, `goal_index?`, `goal_count?` |
| `workflow.transition` | a transition tool's record is persisted | `from`, `to`, `tool`, `goal_id?`, `satisfied?` |
| `workflow.phase_retry` | 023 §3 | `phase`, `kind: idle|working`, `count`, `limit`, `expected_tool` |
| `workflow.gave_up` | 023 §4 | `phase`, `reason`, `asked: bool` |
| `workflow.paused` / `workflow.resumed` | state change | `reason` |
| `workflow.completed` | `complete` | `summary` (bounded), `files_affected`, `goals: {verified, skipped, deleted}`, usage |
| `workflow.failed` / `workflow.cancelled` | terminal or gave-up | `fail_reason` |
| `goal.list_initialized` | `finalize_goals` / start with goals | `goal_count`, `goals: [{goal_id, text}]` (first 50) |
| `goal.list_mutated` | append, insert, edit, move | `operation`, `goal_id`, `index`, `goal_count`, `active_goal_id`, `active_goal_index`, `source` |
| `goal.control_requested` | 021 §3 step 1 | `operation`, `goal_id`, `reason`, `phase` |
| `goal.plan_mutated` | a control applied | `operation`, `goal_id`, `previous_status`, `disposition`, `reason`, `next_state?`, `source` |
| `goal.verified` | verify success | `goal_id`, `index`, `attempts`, `evidence` (bounded) |
| `goal.mutation_rejected` / `goal.control_rejected` | a refused model call | `operation`, `goal_id?` (≤128 chars), `error_code` |

`task.completed` of a phase task carries `ended_by_tool` (018) and the
`workflow_*` labels from its metadata.

### 3. Client

`internal/client` gains `ListWorkflows`, `StartWorkflow`,
`ListSessionWorkflows`, `GetWorkflowRun`, `PauseWorkflowRun`,
`ResumeWorkflowRun`, `CancelWorkflowRun`, `Goals`, `AddGoal`, `EditGoal`,
`MoveGoal`, `ControlGoal`, each returning typed errors for the `error_code`s
so the TUI can word them.

### 4. Protocol (AMP)

No new envelope type. A workflow run started on a remote session (PRDs
011/012) is started through the remote host's HTTP API by the same client
methods; mirrored events (012) carry the `workflow.*`/`goal.*` kinds
unchanged. `docs/protocol.md` lists the kinds as event payloads a mirror
must forward verbatim.

### 5. Control socket

`ctlsock` gains read-only `{"op":"workflow"}` → the session's active run
summary (phase, goal i/n, state), so Codex/Claude Code peers can ask "how far
is it?" without HTTP. Mutations stay on HTTP (authenticated as the user).

## Public surface

Everything above, documented in `docs/api.md` (new section "Workflow runs"
with each route, payload and event), `docs/protocol.md` (event kinds a
mirror forwards), `docs/control-socket.md`.

## Tests

* `internal/api` handler tests for every route: success, validation,
  `409 workflow_run_active`, `If-Match` conflict, `412` without `If-Match` on
  goal writes, idempotent retries of `POST …/workflows`.
* Event order: for a scripted run, the sequence of `workflow.*`/`goal.*`
  events and phase `task.*` events is golden; each goal event's revision is
  persisted before the event is visible (store spy).
* Client round-trip against an in-process server.

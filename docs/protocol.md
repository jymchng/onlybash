# Agent Message Protocol (AMP) v1.0

AMP is the single envelope used by the Distributed Agent Session Fabric. It is
transport-independent: the same bytes travel over in-process channels
(`ONLYBASH_TRANSPORT=memory`) or NATS JetStream (`nats`).

```json
{
  "protocol_version": "1.0",
  "message_id": "msg_01J...",
  "correlation_id": "tsk_01J...",
  "idempotency_key": "task.submit:tsk_01J",
  "source": { "agent_id": "research-agent", "session_id": "ses_01J", "machine_id": "machine-a" },
  "destination": { "agent_id": "coding-agent", "session_id": "ses_02K", "machine_id": "machine-b" },
  "message_type": "task.delegation.request",
  "payload": { "task": "Analyze the collected research data" },
  "delivery": { "mode": "durable", "priority": "normal", "expires_at": "2026-12-10T16:00:00Z" },
  "timestamp": "2026-12-10T15:00:00Z",
  "hops": 0,
  "auth": { "key_id": "k1", "sig": "base64 HMAC-SHA256" }
}
```

## Fields

| Field | Required | Meaning |
| --- | --- | --- |
| `protocol_version` | yes | `1.0`. |
| `message_id` | yes | Unique id; the dedup key for at-least-once delivery. |
| `correlation_id` | no | Task or conversation this message belongs to. |
| `source` / `destination` | yes | `agent_id` and/or `session_id`, and `machine_id`. A destination with only `machine_id` goes to that machine's inbox. The sending server always sets `source.machine_id`; it sets `source.principal` (`local` or `api-token`) for messages it signs for an API caller. |
| `message_type` | yes | One of the categories below. |
| `payload` | no | Type-specific body. Large data is referenced, not embedded. |
| `delivery.mode` | no | `durable` (JetStream persistence) or `best_effort`. |
| `delivery.expires_at` | no | Reject after this instant. |
| `hops` | no | Incremented per delegation; capped at 16 to stop loops. |
| `auth` | when keys are configured | `{key_id, sig}`: base64 HMAC-SHA256, under the cluster key `key_id`, of the envelope's JSON without `auth` (struct fields in order, map keys sorted). See "Inbox consumers". |

## Message types

| Category | Types |
| --- | --- |
| lifecycle | `session.created`, `session.status`, `session.heartbeat`, `session.pause`, `session.resume`, `session.close`, `session.message` |
| task | `task.submit`, `task.accepted`, `task.progress`, `task.result`, `task.completed`, `task.failed`, `task.cancel` |
| subagent | `subagent.started`, `subagent.progress`, `subagent.finished`: recorded on the parent task when it delegates through the `task` tool, each with the spawning `tool_call_id` (see `docs/api.md`, "Subagent lifecycle events") |
| delegation | `task.delegation.request`, `task.delegation.response`, `task.delegation.cancel` |
| memory | `memory.updated` |
| artifacts | `artifact.created`, `artifact.available` |
| approval | `action.approval_required`, `action.approval_decision`; task events `question.asked` / `question.answered` for the `ask_user_question` tool, permission prompts (`kind:"permission"`) and plan approval (`kind:"plan"`); `model.restart` when a streamed model call is sent again (clients drop its streamed text); `model.retry` while a refused or failed model request waits to be sent again (attempt, delay, status, reason; see `docs/api.md`); `model.waiting` while a provider sends nothing, with `over` at its end; `model.reasoning_off` when earlier replies have no reasoning to send back and thinking is turned off (once per run); `model.effort_off` when the provider takes no effort level and the request went without one; `model.learned` when a refusal said something else about the model, such as its longest reply (kind, limit, until); `budget.unpriced` when a dollar budget cannot be measured because the model has no known price; `tool.repeated` for identical calls in a row (opt-in); `tool.output` with the newest lines of a running command; `hook.started`, `hook.finished` and `hooks.withheld` for command hooks; `monitor.started` for the monitor of a plugin; `permission.mode` when the run changes the session's permission mode, which `GET /v1/sessions/{id}` reports as `permission_mode` (see `docs/api.md`, "Questions", "Permission modes") |
| health | `health.ping`, `health.pong` |

Task failure diagnostics remain in the existing `task.failed` error payload; terminal clients must not infer successful completion from a transport stream closing. This does not change the AMP envelope or event wire format.

## Addressing and routing

* A **session inbox** is `agent.session.<session_id>.inbox`.
* A **machine inbox** is `agent.machine.<machine_id>.inbox`. It takes requests
  that create sessions, since a session inbox cannot receive before its
  session exists. It also takes answers, and requests for sessions whose
  lease has lapsed: when a destination session does not resolve but names a
  `machine_id`, the envelope goes to that machine's inbox.
* Broadcasts use the message type as subject, e.g. `agent.task.completed`.
* Registry entries carry an endpoint `{transport, address, subject}`.
* Sending to an `agent_id` resolves to the best live session of that agent
  (least loaded, then most recently heartbeated).
* Routing is **location transparent**: the SDK caller does not know whether the
  destination is a goroutine, a container, or another cluster.

## Delivery semantics

* **At least once.** Consumers claim `idempotency_key` (or `message_id`) for a
  bounded TTL before acting; duplicates are acknowledged and dropped.
* **Durable when requested.** JetStream uses a `work`-style consumer with acks.
* **Expiry.** Messages past `expires_at` are rejected with `ErrExpired`.
* **Ordering** is guaranteed per `(session_id, correlation_id)` only.

## Inbox consumers (PRD-014)

Every server consumes its machine inbox and the inbox of every session it
registers, and acts on these requests. Other types are acknowledged and
ignored.

| Type | Sent to | Action | Answers (to the source's machine inbox, same `correlation_id`) |
| --- | --- | --- | --- |
| `task.submit` | session | `payload.prompt` runs as a new turn in the session, or is queued into its running turn. With `payload.mode`, the permission mode of the agent that sends it, the turn gets no looser one, and a running turn in a looser one refuses it (`task.failed`, reason `mode`) | `task.accepted{status: started\|queued, session_id, task_id}`, then `task.completed{session_id, task_id, output}` or `task.failed{reason, error}` when the turn ends |
| `task.delegation.request` | machine | Starts a session as `spawn_session` does (`payload.{prompt, name, project_dir, workspace{dir, git{url, ref}}, model, effort, permission_mode, isolation, origin{session_id, task_id, tool_call_id, notify}}`). The new session's `spawned_by.host` is `fabric:<source machine>`. Only when settings `fabric.acceptSpawn` is true (default false). | `task.delegation.response{status: accepted, session_id, task_id, name, project_dir, origin}` or `{status: refused, reason, error}`, then `task.completed` / `task.failed` for the first turn |
| `task.cancel`, `task.delegation.cancel` | session | Cancels `payload.task_id`, or every running turn of the session | `task.accepted{status: cancelling, task_ids}`; the turn's own `task.failed{reason: cancelled}` follows |
| `session.close` | session | Closes the session, as `POST /v1/sessions/{id}/close` does, after stopping its turns | `session.status{status: stopped}` |
| `session.message` | machine | `payload.{to, message}`: what the source session writes to a session here that started it or wrote to it. It arrives as a notice, never as a prompt of the user | `task.accepted{status: queued}` or `task.failed{reason: refused\|no_session}` |
| `health.ping` | machine | — | `health.pong{machine_id}` |

Every answer names the requesting session in `payload.reply_to_session`. A
`task.completed` carries at most 64 KiB of `output`. When the output is
longer, it carries `truncated: true` and `output_bytes`, and the full answer
stays in the session's transcript on its machine.

Before acting on an envelope, a consumer checks four things:

1. **Signature.** With `ONLYBASH_FABRIC_KEYS` set, an envelope without
   `auth`, or whose signature does not verify under the key it names, is
   dropped and not answered. A server signs with the first listed key and
   accepts any listed key, so a key rotates in three steps. First add the
   new key first on every server. Then wait out the old key's in-flight
   messages. Then remove the old key.
2. **Source.** `source.machine_id` must be named. A source session this
   server knows must live on that machine. Otherwise the machine must be
   known: this one, one with a live session in the registry, or one this
   server has sent a request to.
3. **Duplicates.** The consumer claims `amp:<idempotency_key or message_id>`
   for 24 h. Answers always use their `message_id`. A redelivered or
   replayed envelope is acknowledged and dropped.
4. **Expiry.** An envelope past `delivery.expires_at` is answered with
   `task.failed{reason: "expired"}`.

On NATS, the consumers start only when keys are configured. Without keys,
anyone on the bus could start work. In process (the memory transport) they
always run, since only this server can publish there.

The requesting side works like this. `spawn_session(host: "<machine_id>")`
on a clustered server uses the fabric when no `remoteHosts` entry has that
name and that machine answers a `health.ping` within 2 s. It waits up to
20 s for the `task.delegation.response`, then records a mirror
`<machine_id>:<session_id>` with `remote.via: "fabric"`. Each
`task.completed` / `task.failed` then updates the mirror and becomes the
notice (PRD-010) of the session in `reply_to_session`, once per remote task
and session; a message that joined a running turn gets an answer of its own.
The started session writes back with `session.message` (`{to, message}`, to
the machine's inbox), accepted only for the session that started it or wrote
to it and answered with `task.accepted` or `task.failed`. On a fabric mirror,
`send_message` sends `task.submit`, `session_status stop` sends
`task.delegation.cancel`, and `session_status output` returns the latest
answer the machine reported. The machines of a cluster share one store
(Postgres) and one NATS.

## Registry leases

Every registration carries a lease:

```json
{
  "session_id": "ses_01J",
  "agent_id": "research-agent",
  "machine_id": "machine-a",
  "endpoint": { "transport": "nats", "subject": "agent.session.ses_01J.inbox" },
  "status": "running",
  "lease_expiry": "2026-12-10T15:00:30Z",
  "last_heartbeat": "2026-12-10T15:00:00Z"
}
```

A sweeper expires leases; an expired session becomes `offline` and drops out of
agent resolution. Sessions heartbeat well inside the TTL (default 30s lease,
10s heartbeat).

## Checkpoints

```json
{
  "checkpoint_id": "ckpt_015",
  "session_id": "ses_01J",
  "task_id": "tsk_01J",
  "transcript_ref": "file:///.../transcript.json",
  "workspace_ref": "file:///.../workspace",
  "execution_state": "running",
  "last_completed_step": "turn-12",
  "turn": 12,
  "resources": { "used_tokens": 42000, "used_cost": 0.31 },
  "created_at": "2026-12-10T15:30:00Z"
}
```

Restoring a process is not restoring an agent: resume replays the transcript and
task state, and the model reconstructs its position.

## Session control sockets

Next to the fabric, each session of the per-user daemon listens on a Unix
domain socket, `uds:$XDG_RUNTIME_DIR/onlybash/<session-id>.sock` (or
`/tmp/onlybash-socks-<uid>/…`). This is the local, direct way for other
agents on the machine (Codex, Claude Code, other OnlyBash sessions) to reach
it. The wire format is newline-delimited JSON (`send`, `status`, `ping`),
and only the owning user may connect. See [control-socket.md](control-socket.md).

## Spawned-session lineage and notices

A session started by another with `spawn_session` (PRD-009) is a separate
top-level conversation, not a delegation: no `task.delegation.request`
envelope is sent and the task has no `parent_task_id`. The link is data on
the session record, `spawned_by {session_id, task_id, tool_call_id, host,
at, notify}`, which `GET /v1/sessions?spawned_by=` filters on. Starting is
idempotent per spawning tool call: the daemon claims the key
`spawn:<spawner-session>:<tool-call-id>` for 24 h before creating
anything, so a retried call returns the session it already made.

When a spawned session's top-level turn ends, the spawner gets a
completion notice (PRD-010). It travels in-process, as background-shell
and subagent notices do: queued for the spawner session and read as a
`<task-notification>` at its next model call; an idle spawner gets a turn
for it, unless `notifySpawner` is `"queue"`. Delivery is at most once and not durable. See
[api.md](api.md#spawned-sessions-spawn_session-session_status).

## Sessions on remote hosts

Across machines (PRD-011, PRD-012, PRD-015) nothing new goes on the
fabric: the origin daemon talks to the host's **HTTP API** with the host's
bearer token. Hosts announce `api_version` 1, `machine_id` and
`capabilities` in `GET /v1/runtime/info`; the origin refuses a host with
another `api_version` or without `sessions` and `events.stream`.

* **Spawn**: `POST /v1/remote/spawn` with an `origin {machine, session_id,
  task_id, tool_call_id}` and `Idempotency-Key:
  spawn:<machine>:<session>:<tool-call-id>`. The host finds a retry by
  `spawned_by.host` + `tool_call_id`, so one tool call makes one session.
  A local workspace travels as a git bundle (`POST /v1/remote/bundles`).
* **Mirror**: the origin stores `<host>:<remote id>` with a `remote` block
  and follows the host's `GET /v1/events/stream?session_id=a,b,…`
  (reconciling every 30 s, backing off up to 30 s while the host is down).
* **Notices**: the host never sends one. The origin turns each finished
  top-level task into a notice for the session that asked (the spawner, or
  the sender of the message that started it), after reading the answer and then
  recording the task id in the mirror's `notified` list: at most once, and a catch-up after a
  disconnect sends what was missed exactly once.
* **Messages and approvals** go over the host's API (`/v1/messages`,
  `/v1/agents/{id}/tasks`, `/v1/approvals/{id}/answer|decision`), the last
  through the origin's proxy `/v1/remote/hosts/{host}/…`.

No secret of the origin (its API token, provider keys, auth.json) is sent
to a host; only the host's own token, in `Authorization`.

A host reached **over SSH** (PRD-013) speaks the same API through a tunnel:
the origin runs `onlybash daemon ensure --json` there, reads the remote
daemon's control key over the SSH channel, and forwards the daemon's
loopback port to a local Unix socket. The control key is that host's
bearer token, held in memory only.

## Workflow runs (PRD-018, PRD-024)

A workflow run drives a session through phases. Each phase is an ordinary
task on the session, so it emits the usual `task.*` events. A phase task's
metadata carries `workflow_run_id`, `workflow_phase` and `workflow_attempt`,
and `workflow_phase_model` when settings `goalFlow.models` names a model
for the phase (PRD-026; the task runs on it, on the session's provider). A
run started with `goal_flow_headless` in its settings gives its phase tasks
no `interactive` key and `no_approval_queue`.
A `task.completed` that a turn-ending tool produced names it in
`ended_by_tool`.

A run's own events are served by `GET /v1/workflow-runs/{id}/events`
(long-polled with `after_seq` and `wait`):

| Event | Data |
| --- | --- |
| `workflow.started` | `intent`, `start_phase` |
| `workflow.phase` | `phase`, `phase_iteration`, `task_id`, `attempt`, the active goal's position and text, `goal_count` |
| `workflow.transition` | `from`, `to`, `tool` or `control`, `goal_id`, `goal_index`, and the implementation's `summary`/`files` |
| `workflow.phase_retry` | `phase`, `kind` (`idle`/`working`), `count`, `limit`, `expected_tool`, `error` |
| `workflow.paused` / `workflow.resumed` / `workflow.cancelled` | `reason`, `phase` |
| `workflow.gave_up` | `phase`, `reason`, `asked` |
| `workflow.saved` | — |
| `workflow.completed` | `summary` (whole, up to 16,384 characters), `files`, goal counts by status, `phase_tasks` |
| `workflow.failed` | `fail_reason`, `reason`, goal counts, `phase_tasks` |
| `goal.list_initialized` / `goal.list_mutated` / `goal.plan_mutated` | `revision`, `operation`, `goal_id`, `source`, `goal_count`; `goals` on initialisation; `check` for operation `check_set`; `had_person_check` when a goal is skipped or deleted with the person's check not passed |
| `goal.control_requested` | `operation`, `goal_id`, `reason` (applied at the boundary) |
| `goal.check_started` | `goal_id`, `index`, `source` (`person`/`model`), `command`, `timeout_seconds` |
| `goal.check_finished` | `goal_id`, `index`, `source`, `command`, `outcome` (`passed`/`failed`/`not_run`), `exit_code`, `duration_ms`, `output_tail`, `reason`. A check that was stopped or went stale has no finish event |
| `goal.verified` | `revision`, `goal_id`, `index`, `goal_count`, `attempts`, `evidence`, `text` |

`workflow.phase` carries `attempt_limit`: settings
`goalFlow.maxPhaseAttempts` (default 5) for idle turns, three times that
for turns that worked.

Every tool schema the workflow offers has `"required"` as an array, never
`null` (some providers refuse `null`).

Runs are stored (`workflow_runs` in Postgres) and claimed by one daemon at a
time. The claim is the run's `owner` with a `lease_expiry` that the owner
renews. Servers sharing a database take over a run only after its lease
lapses (PRD-022).

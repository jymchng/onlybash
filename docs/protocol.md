# Agent Message Protocol (AMP) v1.0

AMP is the single envelope used by the Distributed Agent Session Fabric. It is
transport-independent: the same bytes travel over in-process channels, NATS
JetStream, Unix Domain Sockets, gRPC or an A2A adapter.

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
  "hops": 0
}
```

## Fields

| Field | Required | Meaning |
| --- | --- | --- |
| `protocol_version` | yes | `1.0`. |
| `message_id` | yes | Unique id; the dedup key for at-least-once delivery. |
| `correlation_id` | no | Task or conversation this message belongs to. |
| `source` / `destination` | yes | `agent_id` and/or `session_id`; `machine_id` for diagnostics. |
| `message_type` | yes | One of the categories below. |
| `payload` | no | Type-specific body. Large data is referenced, not embedded. |
| `delivery.mode` | no | `durable` (JetStream persistence) or `best_effort`. |
| `delivery.expires_at` | no | Reject after this instant. |
| `hops` | no | Incremented per delegation; capped at 16 to stop loops. |

## Message types

| Category | Types |
| --- | --- |
| lifecycle | `session.created`, `session.status`, `session.heartbeat`, `session.pause`, `session.resume`, `session.close` |
| task | `task.submit`, `task.accepted`, `task.progress`, `task.result`, `task.completed`, `task.failed`, `task.cancel` |
| subagent | `subagent.started`, `subagent.progress`, `subagent.finished`: recorded on the parent task when it delegates through the `task` tool, each with the spawning `tool_call_id` (see `docs/api.md`, "Subagent lifecycle events") |
| delegation | `task.delegation.request`, `task.delegation.response`, `task.delegation.cancel` |
| memory | `memory.updated` |
| artifacts | `artifact.created`, `artifact.available` |
| approval | `action.approval_required`, `action.approval_decision`; task events `question.asked` / `question.answered` for the `ask_user_question` tool, permission prompts (`kind:"permission"`) and plan approval (`kind:"plan"`); `model.restart` when a streamed model call is sent again (clients drop its streamed text); `permission.mode` when the run changes the session's permission mode, which `GET /v1/sessions/{id}` reports as `permission_mode` (see `docs/api.md`, "Questions", "Permission modes") |
| health | `health.ping`, `health.pong` |

## Addressing and routing

* A **session inbox** is `agent.session.<session_id>.inbox`.
* Broadcasts use the message type as subject, e.g. `agent.task.completed`.
* Redis/registry entries carry an endpoint `{transport, address, subject}`.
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
`<task-notification>` at its next model call (or a new turn, with
`notifySpawner: "turn"`). Delivery is at most once and not durable. See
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
  top-level task into the spawner's notice, after first recording the task
  id in the mirror's `notified` list: at most once, and a catch-up after a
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

# PRD-014: Fabric inbox execution — act on AMP work requests across machines

Status: implemented (v0.8.119) · Wave 4 · Depends on: 010 · Enables: cluster-wide spawning without per-host HTTP

## Problem

The Distributed Agent Session Fabric routes AMP envelopes between machines:
sessions register with leases, `Fabric.Send` resolves an agent or session
to an endpoint, NATS JetStream carries the bytes, and
`POST /v1/fabric/messages` accepts an envelope from any client
(`internal/fabric`, `internal/api/routes_fabric.go`, `docs/protocol.md`).
But **no code subscribes to a session inbox**: `Fabric.Receive` and
`SubscribeBroadcast` have no callers outside tests. A `task.submit` or
`task.delegation.request` sent to a session on another machine is
delivered and then dropped. In a cluster (shared Postgres + NATS, several
`onlybash server` machines) this is the natural path for "start work on the
machine where that agent lives", and today it does nothing.

The protocol also says "authenticate and authorise every message"
(`AGENTS.md`, anti-patterns); envelopes today carry no signature, so a
consumer could not trust one.

## Goal

Every server consumes the inboxes of the sessions it hosts and a
machine-level inbox, and acts on work requests: start a task in a session,
spawn a session (009's semantics), deliver a message, cancel, report
results back to the requester, all at-least-once, idempotent and
authenticated.

## Design

1. **Inbox consumers** (`internal/server/inbox.go`):
   * per hosted session: `Fabric.Receive(sessionID, handler)` when the
     session is registered (`ensureSession`), unsubscribed on close;
   * per machine: subject `agent.machine.<machine_id>.inbox` for requests
     that create sessions (a session inbox cannot receive before the
     session exists).
2. **Handled types** (others are acknowledged and ignored):

   | Type | Destination | Action |
   | --- | --- | --- |
   | `task.submit` | session | new task in the session (as `POST /v1/agents/{id}/tasks` with `session_id`), or queued message if a turn runs |
   | `task.delegation.request` | machine or agent | spawn a session (009) with `payload.{prompt,name,project_dir,model,…}` and `spawned_by` from `source` |
   | `task.cancel` / `task.delegation.cancel` | session | `Executor.Cancel` on the correlated task |
   | `session.close` | session | close as `POST /v1/sessions/{id}/close` |

   Responses go to `source` with the same `correlation_id`:
   `task.accepted` (with the created ids), then `task.completed` /
   `task.failed` (result capped at 64 KiB; larger results as an artifact
   reference), or `task.delegation.response`. The requester's server turns
   those into 010 notices for the spawner.
3. **Idempotency.** Before acting, the consumer claims
   `amp:<idempotency_key or message_id>` (`Store.ClaimIdempotency`, 24 h);
   duplicates are acked and dropped (`docs/protocol.md`, "Delivery
   semantics"). Expired envelopes (`delivery.expires_at`) are rejected with
   `ErrExpired` and answered with `task.failed{reason:"expired"}`.
4. **Authentication.** Envelopes gain `auth: {key_id, sig}`: an
   HMAC-SHA256 over the canonical JSON of the envelope without `auth`, with
   a cluster key (`ONLYBASH_FABRIC_KEYS`, `key_id=base64` pairs, so keys can
   rotate). Consumers reject unsigned or badly signed envelopes and
   envelopes whose `source.machine_id` is not in the registry.
   `POST /v1/fabric/messages` signs on behalf of the API caller (who is
   already authenticated) and records the
   caller in the envelope (`source.principal`).
5. **Authorisation.** A machine accepts `task.delegation.request` only when
   its settings allow it (`fabric.acceptSpawn: true`, default false); hop
   count is capped
   (16, existing).
6. **Tool reach.** With the consumer in place, `spawn_session(host:
   "<machine_id>")` on a clustered server can use the fabric instead of HTTP
   when the target machine is in the registry: the spawner chooses the
   fabric when both servers share the cluster, HTTP (012) otherwise.
   `send_message` reaches sessions on other machines through `task.submit`.
   Mirroring (012) works the same, fed by response envelopes instead of the
   event stream.

## Public surface

* AMP: `auth` field; machine inbox subject; response semantics per type
  (`docs/protocol.md`).
* Settings `fabric.acceptSpawn`; env `ONLYBASH_FABRIC_KEYS`.
* `GET /v1/fabric/sessions` shows `machine_id` and whether each session's
  inbox is consumed (`consuming: true`).

## Compatibility and parity

Claude Code has no cluster fabric; this completes OnlyBash's own DASF design
(`docs/ARCHITECTURE.md`). Single-machine installs (memory transport) gain
the consumer too, which makes `POST /v1/fabric/messages` with `task.submit`
work locally; unsigned envelopes are refused only when keys are configured,
otherwise accepted from the local API only (memory transport).

## Risks

* **Double execution** across redeliveries: idempotency claim before any
  side effect; CAS task transitions.
* **Key distribution:** documented in `docs/OPERATIONS.md`; servers refuse
  to start the consumer on NATS without keys.
* **Back-pressure:** JetStream work consumer with max-ack-pending bounded by
  the executor's capacity.

## Tests

* `TestInboxTaskSubmitStartsTask`, `TestInboxDuplicateIgnored`,
  `TestInboxExpiredRejected`, `TestInboxCancel`.
* `TestDelegationRequestSpawnsSessionAndResponds` (two servers sharing one
  in-memory fabric and store: A asks B's machine inbox; A receives
  `task.accepted` then `task.completed` and delivers a notice).
* `TestUnsignedEnvelopeRejectedWithKeys`, `TestKeyRotation`.
* NATS variants run where `transport_nats_test.go` runs.

## Acceptance

Two servers on one NATS and one Postgres (docker compose): a run on A spawns
a session on B's machine through the fabric, B executes it, A's
conversation receives the completion notice; replaying the same envelope
does nothing.

## Implementation notes (v0.8.119)

* `internal/fabric/auth.go`: `Keys` (`ParseKeys`, `Sign`, `Verify`).
  `Message.CanonicalBytes` is the envelope's JSON without `auth`. `Sign`
  first gives the payload its JSON round-trip shape, so a struct in the
  payload signs the same bytes the receiver re-encodes. Keys must be at
  least 16 bytes.
* The fabric stamps `source.machine_id` and signs in `Send` and `Publish`
  when keys are configured (`Config.Keys`). A destination with only
  `machine_id` goes to `agent.machine.<id>.inbox`. A session destination
  that does not resolve but names a machine falls back to that machine's
  inbox, so a session whose lease lapsed (idle) still receives. On NATS,
  machine inboxes get the durable work queue too.
* `OnRegistration` tells the server about registrations made through
  `Registry()`. The server consumes the inbox of each session registered on
  its machine (`internal/server/inbox.go`). The registry no longer treats
  mirrors as endpoints.
* **Answers go to the source's machine inbox**, not its session inbox, with
  `payload.reply_to_session`. Sessions are registered only while they run
  (no heartbeat between turns), so a session inbox is often not consumed
  when a turn ends.
* **Source check.** The PRD's "source machine in the registry" became:
  `source.machine_id` is required, and a source session the server knows
  must live on that machine. An unknown session's machine must be this one,
  have a live registration, or be one this server sent a request to. A
  machine with no live session is otherwise invisible, so `spawn_session`
  first sends `health.ping` to the machine inbox (2 s) to decide whether
  `host` is a fabric machine.
* Results over 64 KiB are truncated (`truncated`, `output_bytes`), not
  stored as an artifact. The full answer stays in the session's transcript
  on its machine.
* On B, the spawned session's `spawned_by.notify` is false: the notice
  reaches the spawner through A's own `notifySpawner`, fed by
  `task.completed`.
* A fabric mirror (`remote.via: "fabric"`) has no follower. `session_status
  output` returns the latest answer (`remote.last_output`). `attach`,
  `logs` and `rm --on-host` with `<machine>:<id>` do not go through the
  fabric; on a shared store the session's own id works from any server.
* Live run (NATS 2.10 with JetStream, PostgreSQL 18, two servers,
  gpt-6-luna): `evidence/sessions-wave4/`.

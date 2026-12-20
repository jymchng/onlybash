# Sessions wave 4 — live run (PRD-014, scenario S12)

2026-12-20, on one machine, two OnlyBash servers of one cluster:

- NATS 2.10.24 with JetStream (`nats-server -js`, built from source) and
  PostgreSQL 18 (a local `initdb` cluster): the shared bus and store.
- **machine-a**: the per-user daemon (`ONLYBASH_MACHINE_ID=machine-a`), with
  a gpt-6-luna model behind the `localhost:4000` gateway.
- **machine-b**: `onlybash server --addr 127.0.0.1:18081`
  (`ONLYBASH_MACHINE_ID=machine-b`, `ONLYBASH_FABRIC_ACCEPT_SPAWN=1`), with the
  same model.
- Both had `ONLYBASH_TRANSPORT=nats`, the NATS URL, the Postgres URL and the
  same `ONLYBASH_FABRIC_KEYS` (one random 32-byte key, `k1`).

| File | Shows |
| --- | --- |
| [01](01-spawn-through-fabric-and-notice.txt) | A run on A calls `spawn_session(host: "machine-b")`. B starts the session; its `spawned_by` is `fabric:machine-a:<spawner>`. B runs `wc -l notes.txt` and `uname -n` (`3 notes.txt`). A's mirror goes to `idle` with the answer, and A's run gets `session.notice_delivered` (`completed`). The idempotency claims (`amp:…`) are listed. |
| [02](02-wire-cancel-and-send-message.txt) | Every envelope on the machine inboxes, captured on NATS. All are signed with `k1`, and answers carry the request's `correlation_id`. In the second run the model stopped the session (`task.delegation.cancel` → `task.failed{reason: cancelled}` → a notice) and then messaged it (`send_message` → `task.submit` → `task.accepted` → `task.completed`). |
| [03](03-replay-and-refused-envelopes.txt) | The captured request was replayed on the bus: nothing happened. An unsigned copy and a tampered copy were refused (`envelope is not signed`, `envelope signature does not verify`). |
| [04](04-fabric-sessions-consuming.txt) | `GET /v1/fabric/sessions` on B shows its hosted session with `consuming: true`. Mirrors are no longer listed: the run found that bug, and it is fixed. |
| [05](05-api-task-submit-signed-for-caller.txt) | `POST /v1/fabric/messages` with `task.submit`. The server replaced the caller's forged `source.machine_id` and `auth`, signed the envelope itself, and the turn ran (`message_from fabric:machine-b:curl`, result `submit-ok`). |

`$J` stands for the job's scratch folder.

# PRD-012: Spawning sessions on a remote host, and mirroring them locally

Status: implemented (v0.8.116) · Wave 2 · Depends on: 009, 010, 011 · Enables: 015, 016

## Problem

With named, verified hosts (011) and a local `spawn_session` (009), the
model still cannot start work on another machine: nothing creates a session
there, nothing brings its progress back, messages cannot reach it, and the
remote server has no copy of the local files.

## Goal

`spawn_session(host: "build-box", …)` starts a session on the remote
server and returns at once. Locally the session appears like any other: in
`send_message`'s recipients, in `session_status`, in the agents hub with a
host label, and its completion produces the same notice (010). The remote
server stays the source of truth for the remote session.

## Design

1. **Remote spawn.** The local `SessionSpawner` (009) dispatches on
   `req.Host`. For a remote host it calls, through the host's client (011):
   1. `POST /v1/remote/spawn` on the remote server, a new endpoint that
      performs exactly 009's local spawn there in one idempotent call:
      body `{prompt, name, project_dir, model, effort, permission_mode,
      isolation, workspace, origin: {host, session_id, task_id,
      tool_call_id}}`, header `Idempotency-Key: spawn:<local
      session>:<tool_call_id>`. It returns 009's `SpawnResult` with the
      remote ids.
   2. Records a **mirror** locally (below) and returns
      `{session_id: "<host>:<remote session id>", host, name, status:
      "started", attach: "onlybash attach build-box:<name>"}`.

   The remote agent is the remote server's own default agent (its
   providers, keys and settings); the local model may only pick among the
   models that server offers (`GET /v1/models` on it). Local credentials,
   provider keys and settings are never sent.
2. **Workspace on the remote host** (`workspace` field), one of:
   * `{"dir": "/srv/work/api"}` — an existing folder there (default:
     `defaultProjectDir` from 011);
   * `{"git": {"url": "…", "ref": "branch|sha"}}` — the remote server
     clones into a fresh folder under its data dir (its own git
     credentials); the result reports the folder and branch;
   * `{"git": {"from_local": true}}` — the local daemon pushes the current
     project's HEAD (and, with `include_uncommitted`, a commit of the work
     tree on a temporary ref) to the remote clone over the API as a git
     bundle (`POST /v1/remote/bundles`, size-capped, default 200 MiB).
   No other file sync. Artifacts come back by reference
   (`GET /v1/tasks/{id}/artifacts` on the remote).
3. **Mirror.** A local `remote_sessions` store record
   `{local_id: "<host>:<remote id>", host, remote_session_id, name,
   spawned_by (010), status, last_seq, updated_at}`. A per-host **follower**
   goroutine in the daemon subscribes to the remote server's
   `GET /v1/events/stream?session_id=…` (PRD-002) for every mirrored
   session of that host. One connection per host: the endpoint's
   `session_id` filter, a single id today, is extended to accept a
   comma-separated list. The follower:
   * updates the mirror's status and last task;
   * on a `task.changed` notice whose `state` is terminal, reads the task's
     result (`GET /v1/tasks/{id}/result`), builds the 010 notice and
     delivers it to the local spawner;
   * on disconnect, reconnects with backoff and catches up from `last_seq`
     with `GET /v1/tasks/{id}/events?after_seq=` (at-least-once; notices
     are deduplicated by remote task id).
4. **Messages.** `send_message(to: "build-box:<name|id>")` forwards to the
   remote server: `POST /v1/sessions/{id}/messages` when its turn is running,
   otherwise a new task in that session (what `messenger.Send` does
   locally). The message carries `message_from: "<local host
   name>:<session id>"`; a remote reply addressed to that comes back through
   the follower as a notice, not as a new local turn (loop safety, 010).
5. **Status and stop.** `session_status` on a remote id reads the remote
   server (`GET /v1/sessions/{id}`, transcript tail) and `stop` calls
   `POST /v1/tasks/{id}/cancel` there.
6. **Remote side marking.** The remote session's `spawned_by` (010) holds
   `{host: "<caller's machine_id>", session_id, task_id}`, so the remote
   hub shows that it was spawned from elsewhere. The remote server applies
   its own permission rules and approval routing: prompts that need a
   person are answered on the remote side or, if the remote setting
   `forwardApprovals` is on, mirrored to the spawner's person (015).
7. **Failure behaviour.** Host unreachable at spawn → tool error naming the
   host and reason, no local record. Host lost after spawn → mirror status
   `unreachable`, `session_status` says so; the remote session keeps
   running and the follower resumes when the host returns.

## Public surface

* Remote server: `POST /v1/remote/spawn`, `POST /v1/remote/bundles`
  (authenticated with the host's token, 011).
* Remote server, since card #525: `PUT /v1/pictures/{name}` and
  `PUT /v1/files/{id}` take the pictures and files that a person puts into a
  prompt for a conversation there (capability `files`).
* `spawn_session.host`, `spawn_session.workspace`.
* Local: mirrored ids `<host>:<id>` accepted by `send_message`,
  `session_status`, `GET /v1/sessions/{id}` (served from the mirror plus a
  live read), the agents hub.
* `docs/api.md` (new endpoints, `host` fields), `docs/protocol.md`
  (mirrored notices, `message_from` with a host).

## Compatibility and parity

Claude Code's Agent tool offers `isolation: "remote"` (a cloud environment,
always background) and `ListAgents`/`SendMessage` reach cloud sessions; this
PRD gives OnlyBash the same with the person's own servers. A server without
the new endpoints is refused by the handshake (011).

## Risks

* **Data leaving the machine.** Only what the spawn names: the prompt and,
  with `from_local`, a git bundle. Both are shown in the tool call; a host
  accepts spawns only with `allowSpawn` (011).
  A file goes only if its mark was in the prompt when the person pressed
  Enter, it has not changed since, and no rule here denies reading it. The
  remote server has no way to ask for one.
* **Event stream load.** One stream per host; filters by session ids.
* **Orphans** when the local daemon is gone for good: the remote session is
  an ordinary session there; the remote person can see and stop it.

## Tests

Two servers in one process (`AGENTS.md`: tests must run two independent
servers): server A spawns on server B through `httptest`.

* `TestRemoteSpawnCreatesSessionOnHost` (B has the session, A has the
  mirror, B's `spawned_by.host` = A's machine id).
* `TestRemoteSpawnIdempotent` (retried tool call → one session on B).
* `TestRemoteSpawnGitWorkspace`, `TestRemoteSpawnBundleFromLocal`
  (bundle size cap).
* `TestFollowerDeliversNoticeOnCompletion`,
  `TestFollowerCatchesUpAfterDisconnect` (no duplicate notice).
* `TestSendMessageForwardsToRemote` (running and idle cases).
* `TestRemoteSpawnSendsNoLocalSecrets` (B sees no provider key, settings or
  token of A in any request body or header).

## Acceptance

On one machine, two daemons with different homes and tokens; the first has
`remoteHosts.box` → the second. A TUI turn spawns a session on `box` that
runs `go test ./...` in a cloned repository; the first daemon's hub shows
`box:<name>` running, then a completion notice arrives in the conversation;
`onlybash attach box:<name>` shows its transcript (015). Evidence saved.

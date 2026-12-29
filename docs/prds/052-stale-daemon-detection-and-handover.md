# PRD-052: Stale daemon detection and seamless handover

Status: proposed · Wave: 4 · Depends on: 028 (reconnect) · Enables: —

## Problem

The TUI and CLI talk to a per-user daemon that the first `onlybash` starts
(`internal/daemon/daemon.go:155-188`). The daemon records the version of the
binary that started it in `daemon.lock` (`Lock.Version`, `daemon.go:34`).

1. **Upgrades do not reach the daemon.** After installing a new binary with
   `install.sh`, a package manager or `go install`, the next `onlybash`
   connects to the old daemon (`Connect` accepts any running daemon whose key
   works, `daemon.go:163-166`). The new TUI runs against the old server:
   new routes 404, new events never arrive, fixed bugs persist. Only
   `onlybash update` restarts the daemon (`cmd/onlybash/cli_lifecycle.go:225-
   270`); only `onlybash status` prints "The daemon runs a different
   version" (`cli_lifecycle.go:46-48`), and only if the person thinks to run
   it.
2. **Silent degradation.** Several client features fall back quietly when the
   server is old (e.g. notifications 404 → polling, `app.go:393`; PRD-033's
   ignored filters). Graceful for mixed fleets, but locally it hides the
   cause: "the new feature doesn't work".
3. **A manual restart interrupts work.** `onlybash restart` stops the daemon
   and cancels running tasks (`daemon.go:250-283`: "Running tasks are
   cancelled; their state is kept"). People avoid it while anything runs —
   including background sessions they forgot about.

## Goal

A client that finds a daemon from a different build says so immediately,
and the daemon is replaced by the new build at the first moment nothing is
running — without the person having to know the commands.

## Non-goals

- Live migration of a running task between processes.
- Auto-updating the binary (that is `onlybash update`).
- Changing remote hosts (PRD-011/013 already negotiate versions per host).

## Design

1. **Identify the build, not just the tag.** The lock and
   `/v1/runtime/info` carry `version`, `commit` and a `build_id` (the
   binary's own hash, computed once at start, or the Go build ID).
   Development builds compare by `build_id`; releases by `version`.
2. **Check on connect.** `Connect` returns the lock; the CLI compares it
   with its own identity. On mismatch:
   - **Nothing running** (`GET /v1/runtime/info` gains `running_tasks` and
     `background_shells` counts): restart the daemon right away with the new
     binary (`Manager.Restart`) and print
     `↻ daemon upgraded v0.8.137 → v0.8.138` (TUI: a dim header row).
   - **Work running:** connect anyway and show a persistent yellow notice:
     `⚠ The daemon runs v0.8.137 (this is v0.8.138); it will switch when idle
     · /restart-daemon to switch now`. Then request a **drain handover**.
3. **Drain handover.** `POST /v1/runtime/handover {binary, build_id}`
   (control key only): the daemon stops accepting new tasks (new submissions
   get `503 {"code":"daemon_handover","retry_after_ms":…}`, which the
   client retries transparently against the new daemon), waits until running
   tasks and foreground shells end (background shells are listed in the
   notice and are not waited on beyond `ONLYBASH_HANDOVER_MAX_WAIT`, default
   30 min, after which the notice asks), then spawns the new binary as the
   next daemon and exits once it is healthy. Connected clients see their
   event streams end with a `daemon.handover` event and reconnect (PRD-028
   cursors make this lossless).
4. **Opt-out.** `daemon.autoUpgrade: "idle" | "prompt" | "off"` in user
   settings (default `idle`). `off` keeps today's behaviour plus the notice.
5. **TUI command.** `/restart-daemon` restarts now, after a confirmation
   listing what will be cancelled.

## Alternatives

- **Refuse to connect to a mismatched daemon.** Blocks the person whenever a
  long task runs.
- **Restart on every mismatch.** Cancels work the person cares about.
- **Run two daemons side by side.** Two schedulers over one store; violates
  the single-owner assumptions of the file store.

## Compatibility

An old daemon has no `/v1/runtime/handover`: the new client then only shows
the notice and offers `/restart-daemon` (today's restart). An old client
connecting to a new daemon is unaffected (the notice logic lives in the
client). Lock-file fields are additive.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S52-1 | Fake daemon with an older version and no tasks: `Connect` restarts it with the new binary and reports the upgrade | `internal/daemon/daemon_test.go` |
| S52-2 | With a running task: no restart; notice text; handover requested | same |
| S52-3 | Handover: new submissions get `daemon_handover` and the client retries against the successor; the running task completes; then the old process exits | `internal/server/handover_test.go` (two servers in one process, per `AGENTS.md`) |
| S52-4 | Streams end with `daemon.handover` and the TUI reconnects with its cursor, no events lost | `internal/tui/stream_restart_test.go` |
| S52-5 | `daemon.autoUpgrade=off`: notice only | `internal/daemon/daemon_test.go` |
| S52-6 | Old daemon (no handover route): notice and `/restart-daemon` path | same |
| S52-7 | Dev builds with equal version but different `build_id` are detected | same |

## Acceptance

- Live run: start the TUI on build A with a background session running,
  install build B, launch B: notice shown; when the session ends the daemon
  is B with no manual step; capture in `evidence/`.
- `go test -race ./internal/daemon ./internal/server ./internal/tui ./cmd/...`
  passes.

## Rollout

One PR. Document in `docs/OPERATIONS.md` (daemon lifecycle), `docs/api.md`
(`/v1/runtime/handover`, `running_tasks`), `docs/configuration.md`
(`daemon.autoUpgrade`), `docs/tui.md` (notice, `/restart-daemon`).

## Implementation notes (wave 4)

- `daemon.Lock.BuildID` (sha256 of the binary, 16 hex), `daemon.Stale`
  (version, and build id for `dev`), `/v1/runtime/info` `build_id`,
  `running_tasks`, `background_shells`, `POST /v1/runtime/handover`
  (control key; exits once idle). Settings `daemonAutoUpgrade`
  (`idle`/`prompt`/`off`), a flat key beside `daemonIdleMinutes` instead of
  `daemon.autoUpgrade`.
- `upgradeDaemon` in the CLI: idle daemon → `Manager.Restart` and
  `↻ daemon upgraded`; busy → handover and a notice.
- Tests: `TestStale`, `TestBuildID`, `TestRuntimeInfoAndHandover`,
  `TestUpgradeDaemonBusy`.
- Differences: the handover does not refuse new tasks with 503 while it
  drains. It waits for the daemon to go idle and keeps serving until then,
  so nothing has to be retried, but a daemon kept busy never switches until
  `onlybash restart`. `/restart-daemon` in the TUI is not done: the TUI's
  client is bound to the old daemon's port, and `onlybash restart` covers
  the need. `ONLYBASH_HANDOVER_MAX_WAIT` is not added.

## Implementation notes (P157)

- Drain: while a handover runs, `POST /v1/agents/{id}/tasks`,
  `/v1/tasks/{id}/resume`, `/v1/sessions/{id}/workflows` and
  `/v1/workflow-runs/{id}/resume` answer `503 daemon_handover` with
  `retry_after_ms` 2000 and `Retry-After` (`DaemonControl.Draining`,
  `TestDrainingRefusesNewWork`).
- Client: the base URL is shared and rebindable (`Rebind`, followed by
  `Rebase` copies); `WithReconnect` gives the daemon client the manager's
  connect, so a `daemon_handover` refusal is waited out, reconnected
  (which starts the newer daemon once the old one exits) and retried
  (`TestHandoverRetryRebinds`).
- `ONLYBASH_HANDOVER_MAX_WAIT` (default 30m, `0` none): past it a daemon
  with only background shells exits; one with running tasks stops draining
  and announces `daemon.handover` `abandoned` (`TestHandoverMaxWait`).
- `daemon.handover` `exiting` goes to the notification stream just before
  the daemon exits; the TUI then reconnects and re-opens its stream. Task
  streams have ended by then: the daemon exits only when no task runs.
- `/restart-daemon` in the TUI: reads `running_tasks` and
  `background_shells`, asks when either is non-zero, restarts through
  `daemon.Manager.Restart` and rebinds the shared client
  (`TestRestartDaemonConfirmsAndRebinds`).
- Fixed: `daemonAutoUpgrade` was not merged from settings files, so it was
  always `idle`.

## Implementation notes (card #501)

- The drain is gone. A question that waited for its person, or a long turn, held
  up every other conversation for 30 minutes; the open terminals gave up after
  half a minute and the prompt was lost, and no schedule ran. The daemon now
  takes work until the first moment in which nothing runs, refuses only while it
  ends (`cmd/onlybash/handover.go`, `TestHandoverHoldsUpNothing`), and says so with
  the capability `handover.open`. A daemon without it is not asked while it works.
- `ONLYBASH_HANDOVER_MAX_WAIT` has no default any more and is for background
  shells only, so an update no longer ends a dev server. `abandoned` is not sent.
- A daemon that is never idle stays on its version until `onlybash restart` or
  `/restart-daemon`, as a session of Claude Code stays on its version.

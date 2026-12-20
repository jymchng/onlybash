# PRD-016: Verification of session spawning — harnesses, scenarios, live evidence, gates

Status: implemented (S1–S13, v0.8.115–v0.8.119) · Waves 1–4 (each scenario lands with its wave; the live run closes each wave) · Depends on: 009–015 (its tests land with each) · Closes the series

## Problem

Session spawning crosses processes, machines and the network. Unit tests per
package (listed in each PRD) cannot show that a spawned session really runs,
reports back, can be attached to, stays inside its limits, and that a remote
host behaves when it drops. The repository rules require that tests run
without network access and that two independent servers can run in one
process (`AGENTS.md`), and that behaviour visible in the TUI is verified
live with tmux and saved (`evidence/`, P73's practice).

## Goal

A reusable harness and a fixed scenario suite that prove PRD-009…015
end to end, runnable in `go test ./...` (no network), plus one recorded live
run, and CI gates that keep them green.

## Design

1. **Two-server harness** (`internal/server/remotetest`, test-only
   package): `NewPair(t)` starts servers A and B in one process, each with
   its own data dir, store, fake provider (scripted per server), token and
   machine id, B behind `httptest.NewTLSServer` with its CA written to a
   temp file; A's settings get `remoteHosts.b`. Helpers: `A.Spawn(…)`,
   `B.Sessions()`, `A.Notices(sessionID)`, `B.Drop()` / `B.Restore()`
   (closes and reopens B's listener to simulate a lost host).
2. **Shared-fabric pair**: the same with a shared in-memory fabric and
   store for PRD-014 (`NewClusterPair(t)`), and a NATS variant where the
   existing NATS tests run.
3. **SSH stub** (`scripts/testdata/ssh-stub`): records argv, runs remote
   commands locally against B's home, forwards `-L` sockets to B (013).
4. **Scenario suite** (`internal/server/spawn_scenarios_test.go`), each a
   table entry with assertions on store state, events and fake-provider
   requests:

   | # | Scenario | PRDs | Wave |
   | --- | --- | --- | --- |
   | S1 | Local spawn → runs → hub lists → notice to spawner | 009, 010 | 1 |
   | S2 | Retried tool call → one session | 009 | 1 |
   | S3 | Spawned session sends its own session id; its subagents send its id | 009, P103/P105 | 1 |
   | S4 | `session_status` status/output/stop/list; foreign session refused | 010 | 1 |
   | S5 | Spawned session keeps its own mode when the spawner's mode changes, and keeps running when the spawner is stopped or deleted | 009, 010 | 1 |
   | S6 | Remote spawn on B with git workspace → follower notice on A; B has `spawned_by.host` = A | 011, 012 | 2 |
   | S7 | B drops mid-turn → mirror `unreachable` → B restored → one notice, no duplicate | 012 | 2 |
   | S8 | `send_message` A → B running and idle; reply returns as a notice, not a turn | 012, 010 | 2 |
   | S9 | No A secret (provider key, token, settings) appears in any request B receives | 012 | 2 |
   | S10 | B without `allowSpawn` refuses the spawn; A reports the host's reason | 011, 012 | 2 |
   | S11 | SSH host: bootstrap, tunnel, spawn, idle close | 013 | 3 |
   | S12 | Fabric: delegation request to B's machine inbox → accepted → completed → notice; replay ignored; unsigned refused | 014 | 4 |
   | S13 | Attach to B's session through A's proxy; forwarded approval answered on A | 015 | 2 |
5. **Live run** (manual, recorded at the end of each wave — wave 1 with one daemon, waves 2–4 with two): two daemons with
   different homes on one machine, a real provider, tmux; steps from each
   PRD's Acceptance; captures under `evidence/` with the commands used;
   Claude Code comparison captures (`--bg`, `agents`, `attach`) under
   `research/claude-code-agent-ux/screenshots/` for the parity notes.
6. **Gates.**
   * The scenario suite is part of `go test ./...` (fast: fake providers,
     loopback only; budget < 20 s total under `-race`).
   * A mutation check per key rule: copying the spawner's mode into the
     spawned session makes S5 fail; removing the follower's dedup makes S7
     fail (documented in the PR).
   * `docs/api.md`, `docs/protocol.md`, `docs/configuration.md`,
     `docs/tui.md` and the guide are updated in the PR that changes them;
     `REQUIREMENTS.md`/`PROGRESS.md` record each PRD's landing.

## Public surface

None beyond test helpers and docs.

## Risks

* **Flaky network-shaped tests:** everything runs on loopback with explicit
  synchronisation (events, not sleeps); timeouts ×10 under `-race`, as the
  performance budget tests do.
* **Harness drift from production wiring:** the pair is built with
  `server.New` and the real `Options`, not hand-assembled internals.

## Acceptance

All thirteen scenarios pass in CI on `main`; the live run's evidence file
lists each PRD's acceptance step with its capture; `docs/prds/README.md`
marks 008–016 ✅ as they land.

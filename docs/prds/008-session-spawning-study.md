# PRD-008: Spawning local and remote sessions from tool calls — study and map

Status: proposed · Depends on: — · Enables: 009–015

## Question

The model can spawn **subagents** (`task`) and message sessions of its own
daemon (`send_message`). It cannot start a **session**: a top-level
conversation of its own, in another project folder, under a model or
permission mode of its choosing, that outlives the turn, and that the person
can attach to, either on this machine or on another machine's OnlyBash
server. This study records what exists at v0.8.111, what Claude Code
offers, the gaps, and the PRDs that close them.

## What exists (v0.8.111)

| Capability | Where | Reach |
| --- | --- | --- |
| Subagent: own agent, task, session, worktree; background; answer as a notice | `runtime/tools_task.go`, `server/delegator.go` | same daemon, linked by `parent_task_id`, depth ≤ 4 (`ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH`) |
| Message a subagent, the parent or another session; an idle one starts a turn | `runtime/tools_message.go`, `server/messenger.go` | same daemon only (`messenger.recipients` lists the store) |
| Background sessions, agents hub, attach, rm | `cmd/onlybash/cli_chat.go` (`--bg`, `SetSessionBackground`), `tui/agents_hub.go` | CLI and TUI only; no tool |
| Per-user daemon on a random loopback port, control key | `internal/daemon` | local only |
| Server with `ONLYBASH_API_ADDR`, one bearer `ONLYBASH_API_TOKEN`, Postgres, NATS | `internal/config`, `internal/api/routes.go` | any host; the token grants everything |
| AMP envelope, registry with leases, NATS transport, `POST /v1/fabric/messages` | `internal/fabric`, `docs/protocol.md` | cross-machine **routing only**: nothing calls `Fabric.Receive`, so a `task.submit` or `task.delegation.request` delivered to a session inbox is never acted on |
| HTTP client for every API route | `internal/client` | usable against any server URL |
| One session id per conversation on model requests | `model/sessionid.go`, `server/conversation.go` (P103, P105) | subagents and teammates resolve to the root session |

## What Claude Code offers

Recorded in `research/claude-code-agent-ux/session-spawning-tools.md` and
`research/claude-code-cli/2.1.353-help.txt`: `--bg`/`attach`/`logs`/`stop`/
`rm`/`respawn`; `--cloud`, `--environment`, `--remote-control`, `--teleport`;
the Agent tool's `isolation: "remote"`; `ListAgents` over subagents,
teammates, local sessions (Unix sockets), cloud and Remote Control sessions;
`SendMessage` with `notify_when_idle`; peers cannot grant permissions and a
peer's request is checked against the receiver's own policy.

## Gaps

1. **G1 — no tool starts a session.** Only the CLI does (`--bg`).
2. **G2 — no lineage or completion signal for sessions.** A session the
   model starts has no `spawned_by`, no "finished" notice back to the
   spawner, no result fetch, no stop.
3. **G3 — no notion of a remote server.** Settings name providers, not
   OnlyBash servers; the client is never pointed at another host from a run.
4. **G4 — no remote spawning or mirroring.** Even with a URL, nothing creates
   a session there, follows its events, forwards messages or shows it in the
   hub.
5. **G5 — remote needs an open port.** A remote server today means exposing
   the API; there is no SSH bootstrap or tunnel.
6. **G6 — the fabric does not act on inbox messages.** Cluster deployments
   cannot hand work to a session on another machine.
7. **G7 — no client surface.** The TUI renders no spawn call, the hub has no
   host column, and `agents`/`attach` cannot reach a remote session.
8. **G8 — no end-to-end proof.** Two servers in one process, an SSH stub and
   a live tmux run are needed to show it works.

## PRD map

| PRD | Wave | Scope | Gaps | Depends on |
| --- | --- | --- | --- | --- |
| [009](009-spawn-session-tool.md) | 1 | `spawn_session` tool: start a top-level local session | G1 | — |
| [010](010-session-lineage-notifications-and-control.md) | 1 | Lineage, completion notices, `session_status` / stop, cleanup | G2 | 009 |
| [011](011-remote-hosts.md) | 2 | Remote hosts: settings, credentials, capability handshake, `onlybash remote` | G3 | — |
| [012](012-remote-session-spawning-and-mirroring.md) | 2 | `spawn_session` with `host`, event mirroring, message forwarding, remote workspaces | G4 | 009, 010, 011 |
| [013](013-ssh-remote-bootstrap.md) | 3 | Remote hosts over SSH: install/start the daemon, tunnel the API | G5 | 011 |
| [014](014-fabric-inbox-execution.md) | 4 | Fabric inbox consumer: act on `task.submit` / delegation over NATS, signed envelopes | G6 | 010 |
| [015](015-session-spawning-client-surface.md) | 1 (local), 2 (remote) | TUI rendering, hub host column, `agents`/`attach`/`logs` for remote sessions | G7 | 009, 010, 012 |
| [016](016-session-spawning-verification.md) | 1–4 (scenarios per wave; live run closes each) | Two-server harness, SSH stub, e2e scenarios, live evidence, parity gate | G8 | all |

### Waves

The series lands in four waves. Each wave ships on its own (merged into
`dev`, released) and leaves OnlyBash working; a later wave never changes
what an earlier wave's tools mean.

| Wave | Theme | PRDs | Delivers | Proven by (016) | Exit criterion |
| --- | --- | --- | --- | --- | --- |
| **1 — Local sessions** | spawn and control sessions on this daemon | 009, 010, 015 (local part) | `spawn_session`, `spawned_by` lineage, completion notices, `session_status`, TUI rows and hub grouping for local spawns | S1–S5 | a model starts a background session, the hub shows it under its spawner, the spawner gets one notice, `session_status` stops it |
| **2 — Remote over HTTP** | the same on another machine's server | 011, 012, 015 (remote part) | `remoteHosts` settings and handshake, `onlybash remote`, `spawn_session` with `host`, remote workspaces, event mirroring, message forwarding, `<host>:<id>` CLI, remote attach, forwarded approvals | S6–S10, S13 | two daemons with different homes: spawn on B from A, mirror survives B dropping, no A secret reaches B |
| **3 — SSH-only hosts** | reach a machine with no open port | 013 | install/start the daemon over SSH, tunnel the API, idle close | S11 | a host reachable only by SSH works as a wave-2 host |
| **4 — Cluster fabric** | hand work over NATS without per-host HTTP | 014 | fabric inbox consumer acting on AMP work requests, signed envelopes | S12 | a delegation request to another machine's inbox is executed once; replays and unsigned envelopes are refused |

016 is not a wave of its own: its harness (two-server pair, SSH stub) and
each scenario land with the PRD it proves, and its **live run** is the last
step of every wave (wave 1: one daemon; waves 2–4: two daemons), with
captures under `evidence/`.

Within wave 1: **009 → 010 → 015 (local)**. Within wave 2: **011 → 012 →
015 (remote)**. Waves 3 and 4 depend only on waves 1–2 (013 on 011; 014 on
010) and may run in either order or in parallel.

The live progress of each wave and each PRD's implementation is tracked in [`README.md`](README.md#progress-tracker--session-spawning) (one table for waves, one for PRDs); update it with every implementation PR.


## Principles that hold for every PRD

* **No prescribed workflow.** The tools describe what they do; nothing in a
  prompt tells the model when to spawn. Limits live in settings, budgets,
  sandboxes and approvals (`AGENTS.md`).
* **Spawned sessions are independent.** A spawned session takes nothing
  from the session that spawned it: its permission mode, settings, budget
  and lifecycle are its own, exactly as for a session started with
  `onlybash --bg` in that folder. Stopping, deleting or changing the mode of
  the spawner never affects it. Lineage (010) is a record, not a
  dependency.
* **Store-owned state.** Lineage, status and results are store records, never
  read back from a transcript.
* **Idempotent spawns.** A spawn claims an idempotency key derived from the
  tool call id, so a retried turn never starts two sessions.
* **One conversation id.** Sessions a conversation spawns send their own
  session id on model requests: a spawned session is a new conversation, not
  a subagent (contrast P105). Its lineage is recorded separately (010).

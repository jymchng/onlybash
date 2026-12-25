# Performance PRDs

Planning documents for making the OnlyBash coding-agent TUI much more
performant, written from a study of the architecture, code quality and hot
paths at v0.8.105.

| PRD | Scope | Depends on |
| --- | --- | --- |
| [000](000-performance-study.md) | Architecture, code-quality and performance study; baseline measurements; PRD map and order | — |
| [001](001-incremental-tui-rendering.md) | ✅ Incremental, cached transcript rendering (block cache, line index, streaming tail) | — |
| [002](002-push-events-and-adaptive-polling.md) | ✅ Push events (`WaitEvents`, `/v1/events/stream`) and adaptive polling in the TUI | 003 |
| [003](003-store-indexing-and-persistence.md) | ✅ Store indexes, paginated/slim lists, subagent and idempotency lookups, incremental autosave | — |
| [004](004-runtime-transcript-and-context-cost.md) | ✅ O(1) transcript size, O(n) prune, coalesced saves, cached context accounting | — |
| [005](005-true-token-streaming.md) | ✅ True token streaming through providers into `model.delta` events and the TUI | 002, 004 (helpful) |
| [006](006-ui-responsiveness-and-off-main-work.md) | ✅ Off-main-thread scans, style cache, smaller value-copied model, key-burst batching | 001 |
| [007](007-benchmarks-and-regression-gates.md) | ✅ Committed benchmarks, budget tests, CI smoke and documented budgets | 001–006 |

Suggested landing order: **001 → 004 → 003 → 002 → 006 → 005 → 007**.

Baseline measurements: [`evidence/158-performance-probe-baseline.txt`](../../evidence/158-performance-probe-baseline.txt).

All seven PRDs are implemented (✅); `docs/OPERATIONS.md` ("Performance
budgets") lists the budgets that guard them and `evidence/163` the numbers. Each implementation PR follows the repository rules in
`AGENTS.md` and `docs/BRANCHING.md` (branch off `dev`,
targeted tests locally, CI on `main`, patch release).

## Session spawning (008–016)

Planning documents for letting a run start **sessions**, not just
subagents, on this machine and on other machines, through tool calls,
written from a study of v0.8.111 and Claude Code 2.1.353
(`research/claude-code-agent-ux/session-spawning-tools.md`).

| PRD | Wave | Scope | Depends on |
| --- | --- | --- | --- |
| [008](008-session-spawning-study.md) | — | Study: what exists, Claude Code parity, gaps G1–G9, map and order | — |
| [009](009-spawn-session-tool.md) | 1 | `spawn_session`: start a top-level background session on this daemon | — |
| [010](010-session-lineage-notifications-and-control.md) | 1 | `spawned_by` lineage, completion notices, `session_status` (status/output/stop/list) | 009 |
| [011](011-remote-hosts.md) | 2 | Remote hosts: `remoteHosts` settings, credentials, handshake, `onlybash remote` | — |
| [012](012-remote-session-spawning-and-mirroring.md) | 2 | Remote spawn (`host`), remote workspaces, event mirroring, message forwarding | 009, 010, 011 |
| [013](013-ssh-remote-bootstrap.md) | 3 | Remote hosts over SSH: install/start the daemon, tunnel the API | 011 |
| [014](014-fabric-inbox-execution.md) | 4 | Fabric inbox consumers act on AMP work requests; signed envelopes | 010 |
| [015](015-session-spawning-client-surface.md) | 1 (local), 2 (remote) | TUI rows, hub grouping and hosts, `<host>:<id>` CLI, remote attach, forwarded approvals | 009, 010, 012 |
| [016](016-session-spawning-verification.md) | 1–4 (scenarios per wave; live run closes each) | Two-server harness, SSH stub, scenarios S1–S13, live run, gates | 009–015 |

**Waves** (each ships on its own and is released before the next):

| Wave | Theme | PRDs | Proven by (016) |
| --- | --- | --- | --- |
| 1 | Local sessions | 009 → 010 → 015 (local) | S1–S5 + live run, one daemon |
| 2 | Remote over HTTP | 011 → 012 → 015 (remote) | S6–S10, S13 + live run, two daemons |
| 3 | SSH-only hosts | 013 | S11 |
| 4 | Cluster fabric | 014 | S12 |

016's harness and scenarios land with the PRD they prove; its live run
closes each wave. Waves 3 and 4 are independent of each other. All are
*proposed*. Spawned sessions are independent of the
sessions that spawned them: they take no permission mode, settings, budget
or lifecycle from them (008, principles).

### Progress tracker — session spawning

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released. Update the row in the same PR that changes the state; the Evidence column names tests and `evidence/` captures, and a wave's state is that of its least-advanced PRD.

**Waves**

| Wave | PRDs | Scenarios (016) | State | Live run | Released in | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| 1 — Local sessions | 009, 010, 015 (local) | S1–S5 | 🚀 | ✅ [evidence](../../evidence/spawn-sessions-wave1/) | v0.8.115 | S1–S5 as tests; live run with gpt-6-luna |
| 2 — Remote over HTTP | 011, 012, 015 (remote) | S6–S10, S13 | 🚀 | ✅ [evidence](../../evidence/remote-sessions-wave2/) | v0.8.116 | S6–S10, S13 as two-server tests; live run here ↔ an SSH box over `ssh -L` |
| 3 — SSH-only hosts | 013 | S11 | 🚀 | ✅ [evidence](../../evidence/remote-sessions-wave3/) | v0.8.117 | S11 as a two-server test over an ssh stub; live run against a real SSH-only box; the two fixes it found re-run live on 2026-12-20 ([05](../../evidence/remote-sessions-wave3/05-live-rerun-of-fixes.txt)) |
| 4 — Cluster fabric | 014 | S12 | ✅ | ✅ [evidence](../../evidence/sessions-wave4/) | v0.8.119 | S12 as a two-server test on one in-process bus and store; live run with two servers on NATS (JetStream) and Postgres |

**PRDs**

| PRD | Wave | Implementation | Branch / PR | Tests | Evidence | Docs (`api.md`, `protocol.md`, guides) | Released in |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 009 `spawn_session` | 1 | 🚀 | #132 | `internal/server/spawner_test.go`, `internal/runtime/tools_spawn_test.go` | [wave 1](../../evidence/spawn-sessions-wave1/) | ✅ | v0.8.115 |
| 010 lineage, notices, `session_status` | 1 | 🚀 | #132 | `spawner_test.go` (notices, status/output/stop/list, foreign refused, S5), store filter tests | [wave 1](../../evidence/spawn-sessions-wave1/) | ✅ | v0.8.115 |
| 015 client surface (local part) | 1 | 🚀 | #132 | `internal/tui/agents_test.go` (rows, notice row, hub marker) | [wave 1](../../evidence/spawn-sessions-wave1/) | ✅ | v0.8.115 |
| 011 remote hosts | 2 | 🚀 | `feat/remote-sessions-wave2` | `internal/remote/remote_test.go`, `TestRemoteHostsFromUserSettingsOnly`, `cmd/onlybash/cli_remote_test.go` | [wave 2](../../evidence/remote-sessions-wave2/) | ✅ | v0.8.116 |
| 012 remote spawn and mirroring | 2 | 🚀 | `feat/remote-sessions-wave2` | `internal/server/remote_test.go` (S6–S10, S13, idempotency, bundle) | [wave 2](../../evidence/remote-sessions-wave2/) | ✅ | v0.8.116 |
| 015 client surface (remote part) | 2 | 🚀 | `feat/remote-sessions-wave2` | `internal/tui/remote_hub_test.go`, `TestRemoteTargetRoutesThroughProxy` | [wave 2](../../evidence/remote-sessions-wave2/) | ✅ | v0.8.116 |
| 013 SSH bootstrap | 3 | 🚀 | #139 (`feat/remote-sessions-wave3`), #142 | `internal/remote/ssh_test.go`, `TestSSHHostSpawnNotifyAndIdleClose`, `TestClientOverUnixSocket`, `TestRemoteAddSSH` | [wave 3](../../evidence/remote-sessions-wave3/) | ✅ | v0.8.117 |
| 014 fabric inbox execution | 4 | ✅ | `feat/sessions-wave4` | `internal/server/inbox_test.go` (S12, submit, duplicate, expired, cancel, close, unsigned/tampered/spoofed, mismatched keys, acceptSpawn), `internal/fabric/auth_test.go` (`TestKeyRotation`, signing, machine inbox), `TestNATSMachineInboxSignedDurable`, `TestRegistrySkipsMirrors`, `TestFabricAcceptSpawnUserScopeOnly` | [wave 4](../../evidence/sessions-wave4/) | ✅ | v0.8.119 |
| 016 verification harness | 1–4 | ✅ S1–S13 | #132, `feat/remote-sessions-wave2`, #139, `feat/sessions-wave4` | `spawner_test.go`, `remote_test.go`, `remote_ssh_test.go` (S11), `inbox_test.go` (S12), `internal/remote/sshtest` stub | [wave 1](../../evidence/spawn-sessions-wave1/), [wave 2](../../evidence/remote-sessions-wave2/), [wave 3](../../evidence/remote-sessions-wave3/), [wave 4](../../evidence/sessions-wave4/) | ✅ | v0.8.115–v0.8.119 |


## `/goal-flow` (017–027)

Planning documents for bringing agenthicc's hallmark `goal_flow` workflow
to OnlyBash as `/goal-flow`: it clarifies an intent, decides an ordered
goal list, implements and verifies one goal at a time (looping back while
verification fails), lets the model and the person change the list
mid-run, and ends with a summary. A phase changes only when its tool call
succeeds, never because of what the model writes. Written from a study of
`agenthicc/src/agenthicc/workflows/goal_flow/runner.py` and OnlyBash
v0.8.114.

| PRD | Wave | Scope | Depends on |
| --- | --- | --- | --- |
| [017](017-goal-flow-study.md) | — | Study: agenthicc's DAG, transition tools, goal-list CRUD, controls, durability, attempts; OnlyBash today; gaps G1–G10; the minimal-harness question | — |
| [018](018-workflow-driver-substrate.md) | 1 | `internal/workflow` driver; runtime `TurnTools` and turn-ending tools; phases as tasks on one session; permission modes only narrow | — |
| [019](019-goal-flow-state-machine-and-transition-tools.md) | 1 | States and DAG; `complete_clarification`, `finalize_goals`, `goal_implemented`, `verify_goal`, `complete_workflow`; phase prompts and limits | 018 |
| [020](020-goal-list-model-and-crud.md) | 1 | Goal records with stable `gol_` ids, statuses, revisions, receipts, limits; `append_goal`/`insert_goal`/`list_goals`; CRUD for the person | 019 |
| [021](021-runtime-phase-controls.md) | 2 | `postpone/skip/bring_forward/delete_goal`, deterministic scheduling, safe-boundary requests applied exactly once | 020 |
| [022](022-workflow-persistence-and-resume.md) | 2 | `WorkflowStore` (memory, file, Postgres), CAS, one owner, durable boundaries, strict codec, resume after a crash | 019, 020 |
| [023](023-phase-attempts-and-give-up.md) | 2 | Idle vs working attempts, reminders, the give-up question, pause/resume/cancel, budgets | 019 |
| [024](024-goal-flow-api-events-protocol.md) | 3 | `/v1/sessions/{id}/workflows` and `/v1/workflow-runs/…` routes, `workflow.*`/`goal.*` events, client, control socket | 019–023 |
| [025](025-goal-flow-tui.md) | 3 | `/goal-flow` commands, status line, Goals tab, transcript rows, Esc, hub, attach | 024 |
| [026](026-goal-flow-cli-background-settings.md) | 4 | `--goal-flow`, `-p` JSON/stream, `--bg`, `onlybash goal-flow …`, `goalFlow` settings and env vars | 024 |
| [027](027-goal-flow-verification.md) | 1–4 | Scripted provider, scenarios S1–S15, crash matrix, fuzzing, benchmarks, live tmux run beside agenthicc | all |

**Waves** (each ships on its own and is released before the next):

| Wave | Theme | PRDs | Exit criterion |
| --- | --- | --- | --- |
| 1 | Core loop (hidden behind `ONLYBASH_EXPERIMENTAL_GOAL_FLOW`) | 018 → 019 → 020 | scripted provider runs clarify → decide → implement/verify ×N → summarize, using the memory store (027 S1–S3, S14) |
| 2 | Safe to leave running | 022 → 021 → 023 | crash matrix, controls, attempts and give-up pass (S4–S6, S9–S11) |
| 3 | Usable by people | 024 → 025 | API and TUI; flag removed; live tmux run (S7, S8, S13) |
| 4 | Everywhere else | 026 | CLI, print mode, background, settings (S12, S15); closing live run beside agenthicc |

027's tests land with the PRD they prove. All are *proposed*. The run is
opt-in: a session without one sees no phase tool, phase prompt or event,
so ordinary prompts behave exactly as they do today.

### Progress tracker — `/goal-flow`

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released. Update the row in the same PR that changes the state; the Evidence column names tests and `evidence/` captures, and a wave's state is that of its least-advanced PRD.

**Waves**

| Wave | PRDs | Scenarios (027) | State | Live run | Released in | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| 1 — Core loop (experimental gate) | 018, 019, 020 | S1–S3, S14 | 🚀 | — | v0.8.120 | behind `ONLYBASH_EXPERIMENTAL_GOAL_FLOW` |
| 2 — Safe to leave running | 022, 021, 023 | S4–S6, S9–S11 | 🚀 | — | v0.8.121 | S10 covered piecewise |
| 3 — Usable by people | 024, 025 | S7, S8, S13 | 🚀 | ✅ [evidence](../../evidence/goal-flow-wave3/) | v0.8.122 | gate removed; live run with gpt-6-luna found six bugs, all fixed and re-run live |
| 4 — Everywhere else | 026 | S12, S15 | 🚀 | ⏳ (beside agenthicc) | v0.8.140 | S12 and S15 as tests against an in-process daemon (P157) |

**PRDs**

| PRD | Wave | Implementation | Branch / PR | Tests | Evidence | Docs (`api.md`, `protocol.md`, `prompts.md`, guides) | Released in |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 018 workflow driver substrate | 1 | 🚀 | #149 | `runtime/tools_turn_test.go`, `workflow/driver_test.go`, `core/workflow_test.go` | — | ✅ `api.md`, `protocol.md`, `ARCHITECTURE.md` | v0.8.120 |
| 019 state machine and transition tools | 1 | 🚀 | #149 | `workflow/goalflow/flow_test.go`, `server/workflow_test.go` (S1, S2) | — | ✅ `prompts.md`, `api.md` | v0.8.120 |
| 020 goal list model and CRUD | 1 | 🚀 | #149 | `workflow/goalflow/flow_test.go`, `server/workflow_test.go` (S3) | — | ✅ `prompts.md` | v0.8.120 |
| 022 persistence and resume | 2 | 🚀 | #152 | `store/workflow_test.go` (memory, file, Postgres), `workflow/driver_test.go` (S9, S11), `server/workflow_test.go` (S9) | — | ✅ `api.md`, `protocol.md`, `OPERATIONS.md` | v0.8.121 |
| 021 runtime phase controls | 2 | 🚀 | #152 | `goalflow/controls_test.go` (S4), `server/workflow_test.go` | — | ✅ `prompts.md` | v0.8.121 |
| 023 attempts and give-up | 2 | 🚀 | #152 | `goalflow/flow_test.go` (S5, S6), `server/workflow_test.go` (S5) | — | ✅ `prompts.md` | v0.8.121 |
| 024 API, events, protocol | 3 | 🚀 | #155, `feat/goal-flow-wave3` | `server/workflow_api_test.go` (routes, events, If-Match, idempotency, control socket, S7 inbox note, S8 esc pause), `workflow/driver_test.go` (shutdown release, periodic takeover), `goalflow/controls_test.go` (schemas) | [wave 3](../../evidence/goal-flow-wave3/) | ✅ `api.md`, `protocol.md` | v0.8.122 |
| 025 TUI | 3 | 🚀 | #155, `feat/goal-flow-wave3` | `tui/goalflow_test.go` (rows, refusals, add-as-intent, row order, Goals tab, status line, hub brief) | [wave 3](../../evidence/goal-flow-wave3/) (S13 live) | ✅ `tui.md` | v0.8.122 |
| 026 CLI, background, settings | 4 | 🚀 | #229 | `cmd/onlybash/cli_goalflow_test.go` (S12, subcommands, flags), `server/goalflow_settings_test.go` (settings, S15, list), `config/goalflow_test.go`, `goalflow/flow_test.go`, `tui/goalflow_test.go` | — | ✅ `api.md`, `protocol.md`, `reference.md`, `configuration.md`, `config-guide.md`, `tui.md`, `env-vars.md` | — |
| 027 verification | 1–4 | 🚀 | waves 1–4 | `model.Script`; S1–S15 | [wave 3](../../evidence/goal-flow-wave3/) | ✅ | v0.8.140 |

## Ergonomics and performance (028–035)

Planning documents from a codebase review for making OnlyBash more ergonomic
and faster: resumable streams, bounded retention, batched writes, cheaper
transcript saves, honest list queries, a lighter hub, transcript search and
agent-record hygiene. Each is grounded in the code it cites.

| PRD | Wave | Scope | Depends on |
| --- | --- | --- | --- |
| [028](028-resumable-event-streams.md) | 1 | Resumable task event streams: `after_seq` and SSE `id:`, a client cursor, reconnect instead of ending the turn, bounded waits | 002, 005 |
| [030](030-batched-event-persistence.md) | 1 | Batched event persistence: one write per batch, collision-free `(task_id, seq)`, notifications carry the sequence | 003 |
| [031](031-transcript-save-coalescing.md) | 1 | Coalesced transcript saves: encode once after coalescing, benchmark and budget the async path | 004 |
| [029](029-bounded-event-retention.md) | 2 | Bounded event retention: configurable caps in Memory and Postgres, pruning, replay cost | 028, 030 |
| [032](032-list-query-semantics-and-cursors.md) | 2 | List query semantics: reject invalid values, filter before `limit`, wire `label`, real `slim`, cursors | 003 |
| [034](034-transcript-search.md) | 2 | Transcript search: find text in a long conversation and jump to it | 001, 006 |
| [033](033-hub-refresh-without-full-scans.md) | 3 | Hub refresh without full scans: fetch only what is shown, filter server-side, no overlapping fetches | 032 |
| [035](035-agent-record-lifecycle.md) | 3 | Agent record lifecycle: reuse, archive and prune records instead of accumulating them forever | 032 (agent list filters) |

**Waves** (each ships on its own and is released before the next):

| Wave | Theme | PRDs | Exit criterion |
| --- | --- | --- | --- |
| 1 | Streams, saves and batches | 028 → 030 → 031 | A dropped stream resumes from its cursor; event writes are batched; a long run's transcript is encoded once per coalesced save; benchmarks hold the budgets |
| 2 | Retention, queries and search | 029, 032, 034 | Event logs stay bounded with gap signalling; list filters and cursors match their docs; transcript search finds and jumps |
| 3 | Hub and agent records | 033, 035 | The hub refreshes only what is shown; agent records are reused and pruned |

Suggested landing order: **028 → 030 → 031 → 029 → 032 → 034 → 033 → 035**.
Waves 2 and 3 stay shippable in any order within themselves once their
dependencies have landed. All are *proposed*; no implementation has started.

### Progress tracker — ergonomics and performance

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released. Update the row in the same PR that changes the state; the Evidence column names tests and `evidence/` captures, and a wave's state is that of its least-advanced PRD.

**Waves**

| Wave | PRDs | State | Released in | Notes |
| --- | --- | --- | --- | --- |
| 1 — Streams, saves and batches | 028, 030, 031 | ✅ | — | merged in #217 |
| 2 — Retention, queries and search | 029, 032, 034 | ✅ | v0.8.133 (029) | 029 shipped differently; 032 and 034 merged in #217 |
| 3 — Hub and agent records | 033, 035 | ✅ | — | merged in #217 |

**PRDs**

| PRD | Wave | Implementation | Branch / PR | Tests | Evidence | Docs | Released in |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 028 resumable event streams | 1 | ✅ | #217 | `api/stream_test.go`, `client/stream_test.go`, `tui/stream_restart_test.go` | live tmux capture in the branch | ✅ `api.md`, `tui.md` | — |
| 030 batched event persistence | 1 | ✅ | #217 | `server/event_writer_test.go`, store batch tests, `TestPostgresEventSequenceMigration` | — | ✅ `OPERATIONS.md` | — |
| 031 transcript save coalescing | 1 | ✅ | #217 | `TestTranscriptSaveAsync*`, `BenchmarkTranscriptSaveAsyncBurst` | 707 KB/op from 35.6 MB | ✅ `OPERATIONS.md` | — |
| 029 bounded event retention | 2 | 🚀 | #195 | `session_log_test.go`, `memory_session_log_test.go` | — | ✅ `OPERATIONS.md`, `api.md` | v0.8.133 (different design: per-session logs, P148) |
| 032 list query semantics and cursors | 2 | ✅ | #217 | `api/list_query_test.go`, `store/*_list_query_test.go`, `client/list_cursor_test.go` | confirmed property test on 10k tasks | ✅ `api.md`, `OPERATIONS.md` | — |
| 034 transcript search | 2 | ✅ | #217 | `tui/search_test.go`, `keybindings_test.go` | `BenchmarkSearchMatch100k` 16 ms | ✅ `tui.md` | — |
| 033 hub refresh without full scans | 3 | ✅ | #217 | `tui/hub_refresh_test.go`, `agents_test.go` | 10–12× faster; task payload 15.4× smaller | — |
| 035 agent record lifecycle | 3 | ✅ | #217 | `server/agent_reaper_test.go`, store/cmd/api tests | inventory golden updated | ✅ `api.md`, `configuration.md` | — |

## Binary size and performance (036–042)

Planning documents for making the shipped `onlybash` smaller and faster
without removing anything: one canonical release build with a size budget, a
driver-footprint spike, and hot-path work in the model stream decoder, the
TUI transcript cache, the store autosave and SSE delivery, closed by
profile-guided optimization. Written from measurements on the v0.8.133 dev
tree (Go 1.27.4, linux/amd64): the unstripped binary is 27,801,267 B, the
stripped release shape 19,599,623 B, with 332 packages from 59 modules.

| PRD | Wave | Scope | Depends on |
| --- | --- | --- | --- |
| [036](036-release-build-reproducibility-and-size-budget.md) | 1 | One release build recipe, reproducible artifacts, a CI size budget and a feature-inventory golden | — |
| [037](037-postgres-driver-footprint.md) | 2 | Postgres driver footprint: the pgx graph is 4.2 MB of the stripped binary; spike a smaller driver behind the same store | 036 |
| [039](039-streaming-model-decoding.md) | 3 | Streaming model decoding: read lines as bytes, reuse the event value, builder-based text | 007 |
| [040](040-incremental-transcript-cache.md) | 3 | Incremental transcript cache: O(1) dynamic detection, cached expansions, spliced flat lines | 001, 006, 007 |
| [041](041-cheaper-store-autosaves.md) | 3 | Cheaper store autosaves: struct cache keys, a reused pre-sized buffer and cache map | 003, 004, 031 |
| [042](042-leaner-sse-delivery.md) | 3 | Leaner SSE delivery: one writer, no `fmt`, one encoder per stream | 002, 028 |
| [038](038-profile-guided-optimization.md) | 4 | Profile-guided optimization: a committed profile, a regeneration script and a benchstat gate | 036, 039–042 |

**Waves** (each ships on its own and is released before the next):

| Wave | Theme | PRDs | Exit criterion |
| --- | --- | --- | --- |
| 1 | Measure and build | 036 | Makefile, goreleaser and CI share one recipe; `scripts/binary-size.sh --check` is in CI and fails on a +1 MB patch; two builds hash identically; `testdata/inventory.golden` is committed |
| 2 | Link-graph weight | 037 | The stripped linux/amd64 binary is ≥ 2,000,000 B smaller with the full Postgres suite green on a real server, or the PRD is closed with its evidence |
| 3 | Hot paths | 039, 040, 041, 042 | Every benchmark gate hits its target with benchstat (stream throughput ×2, scrolled update −30 %, autosave −30 %, SSE −25 %) and no budget regresses |
| 4 | Profile-guided build | 038 | benchstat shows ≥ 5 % geomean speedup with no benchmark worse by > 3 % and binary growth ≤ 2 % |

Suggested landing order: **036 → 037 → 039 → 040 → 041 → 042 → 038**.
037 is a spike: it lands only if its gate passes. 038 is last so its profile
reflects the optimised code. All are *proposed*; no implementation has
started.

### Progress tracker — binary size and performance

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released. Update the row in the same PR that changes the state; the Evidence column names tests and `evidence/` captures, and a wave's state is that of its least-advanced PRD.

**Waves**

| Wave | PRDs | State | Released in | Notes |
| --- | --- | --- | --- | --- |
| 1 — Measure and build | 036 | 🚀 | v0.8.134 | canonical build, size budget, CI size job, inventory goldens |
| 2 — Link-graph weight | 037 | 🚀 | v0.8.135 | pgx → database/sql + lib/pq; stripped binary −3,293,184 B |
| 3 — Hot paths | 039, 040, 041, 042 | 🚀 | v0.8.136 | parse 2.9× faster, scrolled update ~3× faster, save 33 allocs, SSE delivery allocation-free |
| 4 — Profile-guided build | 038 | ✅ closed | — | PGO gate failed (+10.70 % TUI and +14.06 % store geomean, +147,456 B); no profile committed, no code change |

**PRDs**

| PRD | Wave | Implementation | Branch / PR | Tests | Evidence | Docs | Released in |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 036 release build and size budget | 1 | 🚀 | #200, release #201–#202 | `TestRouteInventory`, `TestToolInventory`, `TestCLIInventory`, `scripts/binary-size.sh` | `--json` + `--timing` in the PR | ✅ `OPERATIONS.md` | v0.8.134 |
| 037 Postgres driver footprint | 2 | 🚀 | #205, release #206–#207 | full Postgres suite under `-race` against a real server | [166](../../evidence/166-postgres-driver-swap.txt) | ✅ `IMPLEMENTATION.md` | v0.8.135 |
| 039 streaming model decoding | 3 | 🚀 | #208, release #209–#210 | `internal/model` suite + `TestSSEReaderLineLimit` | [167](../../evidence/167-hot-paths-wave3.txt) | ✅ PRD note | v0.8.136 |
| 040 incremental transcript cache | 3 | 🚀 | #208 | `TestRenderCacheMatchesLegacy` + benchmarks | [167](../../evidence/167-hot-paths-wave3.txt) | ✅ PRD note | v0.8.136 |
| 041 cheaper store autosaves | 3 | 🚀 | #208 | `internal/store` suite + `BenchmarkMemorySave` | [167](../../evidence/167-hot-paths-wave3.txt) | ✅ PRD note | v0.8.136 |
| 042 leaner SSE delivery | 3 | 🚀 | #208 | `internal/api` stream tests + `BenchmarkStreamDelivery` | [167](../../evidence/167-hot-paths-wave3.txt) | ✅ PRD note | v0.8.136 |
| 038 profile-guided optimization | 4 | ✅ closed | #211 | benchstat A/B, 10 runs | [168](../../evidence/168-pgo-gate.txt) | ✅ PRD note | not released (gate failed, no change) |

## Waiting less and typing less (043–053)

Planning documents from a study of v0.8.137 (`dev` at `f159a1d`) focused on
what a person still waits for or fights with after PRDs 000–042: the prompt
cache, provider throttling, command output, serial tool calls, resume time,
file mentions, prompt history, stale daemons and the CLI. Each finding cites
the code it rests on; [043](043-ergonomics-and-performance-study-2.md)
records the findings (F1–F11) and the measurement behind F3 (10 MiB of shell
output costs 9.1 s and 5.46 GB of allocation in today's live log).

| PRD | Wave | Scope | Depends on |
| --- | --- | --- | --- |
| [043](043-ergonomics-and-performance-study-2.md) | — | Study: findings F1–F11, principles, wave plan, F3 measurement | — |
| [044](044-cache-stable-system-prompt.md) | 1 | Cache-stable system prompt: todos, remaining budget, mode and memory move to a per-request turn-context block after the cache breakpoint; cache-read share surfaced | — |
| [045](045-rate-limit-aware-retries.md) | 1 | Rate-limit-aware retries: one policy, `Retry-After`/reset headers, jitter, bounded total wait, `model.retry` event and countdown | — |
| [046](046-shell-output-capture.md) | 2 | Shell output capture: ring-buffer live log, head + tail capture and truncation, full output spilled to a readable file | — |
| [047](047-parallel-read-only-tool-calls.md) | 2 | Parallel read-only tool calls: contiguous no-approval read-only calls run concurrently, writes are barriers, results stay in call order | — |
| [048](048-live-command-output.md) | 2 | Live output for running commands: `tool.output` tail events, offset reads of shell logs, live tail in the TUI and CLI | 046 |
| [049](049-fast-resume-and-transcript-views.md) | 3 | Fast resume and transcript views: serve transcript bytes, `tail`/range queries, typed decode, tail-first render, cached transcript view | 001, 040 |
| [050](050-file-mention-index.md) | 3 | File mention index: gitignore-aware, every file and directory, incremental, refreshed, fuzzy-ranked | — |
| [051](051-prompt-history-search-and-editor.md) | 3 | Prompt history: ctrl+r reverse search, bounded `history.jsonl` loaded off the first-frame path, ctrl+g compose in `$EDITOR` | — |
| [052](052-stale-daemon-detection-and-handover.md) | 4 | Stale daemon detection and drain handover to the new binary when idle | 028 (reconnect) |
| [053](053-shell-completion-and-cli-suggestions.md) | 4 | Shell completion (`__complete`, `completion <shell>`), subcommand suggestions, no accidental prompts from typos | 036 |

**Waves** (each ships on its own and is released before the next):

| Wave | Theme | PRDs | Exit criterion |
| --- | --- | --- | --- |
| 1 | Waiting on the model | 044, 045 | Byte-identical system prompt across a scripted 20-turn run with todos and a mode switch; cache-read share ≥ 90 % after turn 2 live; a 429 with `Retry-After` succeeds on retry with a visible countdown |
| 2 | Waiting on tools | 046 → 048, 047 | `BenchmarkShellLog10MiB4K` ≤ 50 ms and ≤ 4 MiB; the tail of a long failing command reaches the model with a path to the rest; 6 parallel fetches ≤ 1.3× one; running commands show a live tail |
| 3 | Waiting on the TUI | 049, 050, 051 | First frame of a 5,000-entry resume ≤ 150 ms; `@app.go` offers `internal/tui/app.go` in this repository; ctrl+r and ctrl+g work and history size does not affect start-up |
| 4 | Getting started and staying current | 052, 053 | A stale daemon is detected on connect and replaced when idle without losing events; completion works in bash/zsh/fish; `onlybash statsu` no longer reaches the model |

Suggested landing order: **044 → 045 → 046 → 047 → 048 → 049 → 050 → 051 → 052 → 053**.
Within a wave the PRDs are independent except 048 after 046. All are
*proposed*; no implementation has started.

### Progress tracker — waiting less and typing less

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released. Update the row in the same PR that changes the state; the Evidence column names tests and `evidence/` captures, and a wave's state is that of its least-advanced PRD.

**Waves**

| Wave | PRDs | State | Released in | Notes |
| --- | --- | --- | --- | --- |
| 1 — Waiting on the model | 044, 045 | 🚀 | v0.8.138 | byte-identical system prompt across turns and runs; ten jittered retries honouring Retry-After |
| 2 — Waiting on tools | 046, 047, 048 | 🚀 | v0.8.139 | shell log 9.1 s → 4.0 ms for 10 MiB; head+tail results with a spill file; parallel read-only calls; live tail |
| 3 — Waiting on the TUI | 049, 050, 051 | 🚀 | v0.8.139 | tail-first resume; gitignore-aware fuzzy @ index; ctrl+r and ctrl+g; history load 1.14 s → 55 ms on 52 MB |
| 4 — Getting started and staying current | 052, 053 | 🚀 | v0.8.139 | stale daemons replaced when idle; shell completion, did-you-mean and the typo-prompt guard |

**PRDs**

| PRD | Wave | Implementation | Branch / PR | Tests | Evidence | Docs | Released in |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 044 cache-stable system prompt | 1 | 🚀 v0.8.138 | `feat/wave1-model-wait` | `prompt_cache_test.go` (runtime), `TestAnthropicReminderBlock`, `TestOpenAIAndCodexReminder`, `TestPromptCacheText` | — | ✅ `prompts.md`, `api.md`, `tui.md` | — |
| 045 rate-limit-aware retries | 1 | 🚀 v0.8.138 | `feat/wave1-model-wait` | `model_test.go` S45-1…6, `TestModelRetryEvent`, `TestRetryCountdownLine` | — | ✅ `protocol.md`, `api.md`, `env-vars.md`, `tui.md` | — |
| 046 shell output capture | 2 | 🚀 v0.8.139 | `feat/wave2-tool-wait` | `shell_capture_internal_test.go`, `TestCappedBufferHeadTail` | `BenchmarkShellLog10MiB4K` 4.0 ms / 2.09 MB (from 9.1 s / 5.46 GB) | ✅ `api.md`, `env-vars.md` | — |
| 047 parallel read-only tool calls | 2 | 🚀 v0.8.139 | `feat/wave2-tool-wait` | `parallel_tools_test.go` | six 150 ms reads < 600 ms | ✅ `api.md`, `env-vars.md` | — |
| 048 live command output | 2 | 🚀 v0.8.139 | `feat/wave2-tool-wait` | `TestLiveOutputEvents`, `TestShellsReadOutput`, `TestShellOffsetParams`, `live_output_test.go` | — | ✅ `protocol.md`, `api.md`, `tui.md` | — |
| 049 fast resume and transcript views | 3 | 🚀 v0.8.139 | `feat/wave3-tui-wait` | `transcript_window_test.go`, `resume_tail_test.go` | — | ✅ `api.md`, `tui.md` | — |
| 050 file mention index | 3 | 🚀 v0.8.139 | `feat/wave3-tui-wait` | `mention_index_test.go` | `BenchmarkMentionTargets50k` | ✅ `tui.md`, `env-vars.md` | — |
| 051 prompt history search and editor | 3 | 🚀 v0.8.139 | `feat/wave3-tui-wait` | `history_search_test.go`, `editor_test.go` | `BenchmarkHistoryLoad50MB` 55 ms (from 1.14 s) | ✅ `tui.md`, `env-vars.md` | — |
| 052 stale daemon handover | 4 | 🚀 v0.8.139 | `feat/wave4-cli` | `stale_test.go`, `handover_test.go`, `daemon_upgrade_test.go` | — | ✅ `api.md`, `configuration.md` | — |
| 053 shell completion and suggestions | 4 | 🚀 v0.8.139 | `feat/wave4-cli` | `cli_complete_test.go` | — | ✅ `reference.md` | — |

## Learned from other harnesses (054–068)

Planning documents from a study of DeepSeek Harness, Claude Code, Codex,
Agnes Code, Kiro and Qoder. [054](054-other-harnesses-study.md) records the
findings (F1–F14), the principles and what was rejected; `research/` holds
the mechanics and sources. Its
[update of 2026-12-23](054-other-harnesses-study.md#update-2026-12-23) chose
072–074.

| PRD | Wave | Scope | Learned from | Depends on |
| --- | --- | --- | --- | --- |
| [054](054-other-harnesses-study.md) | — | Study: findings F1–F14, principles, rejected features | all six | — |
| [055](055-keep-and-replay-model-reasoning.md) | 1 | Keep model reasoning in the transcript and replay it to the model that produced it | DeepSeek | — |
| [058](058-command-hooks.md) | 1 | Command hooks at lifecycle events, in Claude Code's settings format, run only after approval | Claude Code | — |
| [059](059-workspace-snapshots-and-file-rewind.md) | 1 | Working-tree snapshots per turn in a private store; `/rewind` can restore files | Kiro, Qoder, Claude Code | — |
| [060](060-os-sandbox-for-the-local-executor.md) | 1 | Opt-in OS sandbox for local commands; limits that cannot be enforced are reported | Codex | — |
| [056](056-honest-cost-and-tool-call-hygiene.md) | 2 | Meter every model call, price windows, a warning for budgets that cannot trip; clean tool-call replay | DeepSeek | 055 |
| [061](061-sandbox-escalation.md) | 2 | Sandboxed commands run without asking; leaving the sandbox needs approval | Codex | 060 |
| [062](062-interrupted-tool-call-notice.md) | 2 | Tell the model when a tool call was cut off and its outcome is unknown | Agnes | — |
| [064](064-executable-goal-checks.md) | 2 | A goal may carry a command that must pass before it is verified; Markdown task-list import | Kiro | 026 |
| [057](057-warm-prefix-compaction.md) | 3 | Compaction reuses the cached request prefix | DeepSeek | 055, 056 |
| [063](063-scheduled-prompts.md) | 3 | Prompts that start at a time or on a schedule | Agnes | — |
| [065](065-background-output-notices-and-server-wake.md) | 3 | `notify_on` for background commands; the daemon wakes idle sessions | Qoder | — |
| [066](066-agent-definition-files.md) | 3 | Subagents defined in Markdown files | Claude Code | 058 |
| [067](067-scoped-instruction-index.md) | 4 | One line per nested instruction file, read on demand | Qoder | — |
| [068](068-on-demand-mcp-tools.md) | 4 | Opt-in: MCP tool schemas fetched when needed | DeepSeek | — |
| [071](071-interactive-terminals.md) | — | Interactive terminals for `bash`: design and costs; recommends one prompt line, not the tool yet | Codex | 046, 048, 060, 061 |
| [072](072-tell-the-person-when-they-are-needed.md) | — | A terminal notification when a turn ends or a question waits while the person is away | Claude Code, Codex | — |
| [073](073-images-the-model-can-see.md) | — | `view_image` shows PNG, JPEG, GIF and WebP files to the model | Claude Code, Codex | — |
| [074](074-keep-an-approval-for-the-project.md) | — | The permission prompt can save its rule for the project | Claude Code, Qoder | 070 |

**Waves**

| Wave | Theme | PRDs |
| --- | --- | --- |
| 1 | Foundations: reasoning, hooks, snapshots, sandbox | 055, 058, 059, 060 |
| 2 | Honest runs: cost, escalation, interruptions, checks | 056, 061, 062, 064 |
| 3 | Running unattended | 057, 063, 065, 066 |
| 4 | Smaller context | 067, 068 |

### Progress tracker — learned from other harnesses

Legend: ⏳ not started · 🚧 in progress · 🔍 in review (PR open) · ✅ merged into `dev` · 🚀 released.

| PRD | Wave | Implementation | Branch / PR | Tests | Docs | Released in |
| --- | --- | --- | --- | --- | --- | --- |
| 055 keep and replay model reasoning | 1 | 🚀 | #238 | named in the PRD | ✅ | v0.8.141 |
| 058 command hooks | 1 | 🚀 | #242 | named in the PRD | ✅ | v0.8.141 |
| 059 workspace snapshots and file rewind | 1 | 🚀 | #244 | named in the PRD | ✅ | v0.8.141 |
| 060 os sandbox for the local executor | 1 | 🚀 | #244 | named in the PRD | ✅ | v0.8.141 |
| 056 honest cost and tool call hygiene | 2 | 🚀 | #240 | named in the PRD | ✅ | v0.8.141 |
| 061 sandbox escalation | 2 | 🚀 | #246 | named in the PRD | ✅ | v0.8.141 |
| 062 interrupted tool call notice | 2 | 🚀 | #238 | named in the PRD | ✅ | v0.8.141 |
| 064 executable goal checks | 2 | 🚀 | #241 | named in the PRD | ✅ | v0.8.141 |
| 057 warm prefix compaction | 3 | 🚀 | #244 | named in the PRD | ✅ | v0.8.141 |
| 063 scheduled prompts | 3 | 🚀 | #246 | named in the PRD | ✅ | v0.8.141 |
| 065 background output notices and server wake | 3 | 🚀 | #246 | named in the PRD | ✅ | v0.8.141 |
| 066 agent definition files | 3 | 🚀 | #244 | named in the PRD | ✅ | v0.8.141 |
| 067 scoped instruction index | 4 | 🚀 | #238 | named in the PRD | ✅ | v0.8.141 |
| 068 on demand mcp tools | 4 | 🚀 | #239 | named in the PRD | ✅ | v0.8.141 |
| 069 plugins | — | 🚀 | #245 | named in the PRD | ✅ | v0.8.141 |
| 071 interactive terminals (part 1: prompt line; part 2: tool, not recommended yet) | — | ⏳ | — | — | — | — |
| 070 folder trust | — | 🔍 | cards #120, #146 | named in the PRD | ✅ | — |
| 072 tell the person when they are needed | — | 🔍 | card #141 | named in the PRD | ✅ | — |
| 073 images the model can see | — | 🔍 | card #142, card #162 | named in the PRD | ✅ | — |
| [074](074-keep-an-approval-for-the-project.md) keep an approval for the project | — | 🔍 | #302 | named in the PRD | ✅ | — |
| [075](075-critical-removals.md) dangerous removals are always asked | — | 🔍 | #290 | named in the PRD | ✅ | — |
| [076](076-allow-what-auto-mode-blocked.md) allowing what auto mode blocked | — | 🔍 | #293 | named in the PRD | ✅ | — |
| 077 find a conversation by what was said | — | 🔍 | card #165 | named in the PRD | ✅ | — |
| 078 spending per day and project | — | 🔍 | card #166 | named in the PRD | ✅ | — |
| [079](079-vim-keys-in-the-prompt.md) vim keys in the prompt | — | 🔍 | card #213 | named in the PRD | ✅ | — |
| [080](080-auto-mode-judge.md) auto mode's judge | — | 🔍 | card #415 | named in the PRD | ✅ | — |
| [081](081-workflow-scripts.md) workflow scripts | — | ⏳ | card P22 | named in the PRD | — | — |

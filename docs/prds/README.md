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
`AGENTS.md`, `docs/BRANCHING.md` and `REQUIREMENTS.md` (branch off `dev`,
targeted tests locally, CI on `main`, patch release).

## Session spawning (008–016)

Planning documents for letting a run start **sessions**, not just
subagents, on this machine and on other machines, through tool calls,
written from a study of v0.8.111 and Claude Code 2.1.353
(`research/claude-code-agent-ux/session-spawning-tools.md`).

| PRD | Scope | Depends on |
| --- | --- | --- |
| [008](008-session-spawning-study.md) | Study: what exists, Claude Code parity, gaps G1–G9, map and order | — |
| [009](009-spawn-session-tool.md) | `spawn_session`: start a top-level background session on this daemon | — |
| [010](010-session-lineage-notifications-and-control.md) | `spawned_by` lineage, completion notices, `session_status` (status/output/stop/list) | 009 |
| [011](011-remote-hosts.md) | Remote hosts: `remoteHosts` settings, credentials, handshake, `onlybash remote` | — |
| [012](012-remote-session-spawning-and-mirroring.md) | Remote spawn (`host`), remote workspaces, event mirroring, message forwarding | 009, 010, 011 |
| [013](013-ssh-remote-bootstrap.md) | Remote hosts over SSH: install/start the daemon, tunnel the API | 011 |
| [014](014-fabric-inbox-execution.md) | Fabric inbox consumers act on AMP work requests; signed envelopes | 010 |
| [015](015-session-spawning-client-surface.md) | TUI rows, hub grouping and hosts, `<host>:<id>` CLI, remote attach, forwarded approvals | 009, 010, 012 |
| [016](016-session-spawning-verification.md) | Two-server harness, SSH stub, scenarios S1–S13, live run, gates | 009–015 |

Landing order: **009 → 010 → 015 (local) → 011 → 012 → 015 (remote) → 013
→ 014 → 016**. All are *proposed*. Spawned sessions are independent of the
sessions that spawned them: they take no permission mode, settings, budget
or lifecycle from them (008, principles).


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

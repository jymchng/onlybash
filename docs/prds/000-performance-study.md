# PRD-000: Architecture, code-quality and performance study

Status: complete — PRD-001…007 implemented (#99–#106, 2026-12-18; after-numbers in `evidence/163`) · Date: 2026-12-16 · Baseline: v0.8.105 (`485160a`)

This study backs the performance PRDs in this directory. It is read-only: no
behaviour is changed by writing it. Measurements are in
`evidence/158-performance-probe-baseline.txt`; they were taken with temporary
Go benchmarks on the shared 8-vCPU host, so treat wall time as
order-of-magnitude and allocation counts as stable.

## 1. What the system is

OnlyBash is an Agent API (`internal/api`), a model-first runtime
(`internal/runtime`), a session fabric (`internal/fabric`), persistence
(`internal/store`) and a Claude-Code-shaped Bubble Tea TUI (`internal/tui`).
The codebase is about 48.3k production Go LOC and 21.6k test LOC; `internal/tui`
is the largest package at 15.6k LOC (82 `m.history =` mutation sites across
16 files, 135 fields in `model`). The runtime loop is 1.4k LOC; the memory
store 1.0k; the SSE handler 94 lines.

The invariants in `docs/ARCHITECTURE.md` are sound and must survive every
change here: agent ≠ session; memory ≠ operational state; state transitions
only through `TaskState.TransitionTo`; budgets/sandbox/approvals enforce
limits; at-least-once with idempotency keys; no hidden global state.

## 2. Findings

Ordered by user-visible impact. Each maps to a PRD.

### F1 — Every TUI frame re-renders the whole transcript (PRD-001)

`model.View()` calls `layout()` → `bodyView()` → `conversationBody()`, which
joins all of `m.history`, replaces the header marker, expands tool-group,
agent-row and error markers, runs `spaceBlocks` (which splits every line and
calls `stripANSI` repeatedly), splits the result again and slices the window
(`internal/tui/app.go:1989-2075`). Bubble Tea calls `View()` after every
message (`tea.go:502`). While scrolled, `Update` calls `bodyLines()` before
and after `m.update` — two more full renders per message
(`app.go:352-368`).

Measured at 120x40 plain: 50 blocks → 9–18 ms/View, 200 blocks → 41–53 ms,
1,000 blocks → 161–220 ms and ~9.8 MB allocated. A scrolled animation tick
does 2 body renders plus the renderer's View: 50 blocks 11–21 ms, 200 blocks
50–82 ms, 1,000 blocks 290–371 ms. At 60 fps the TUI cannot keep a long
conversation responsive.

Related: 20 per-call `newStyles` sites build lipgloss styles from scratch on
hot render paths (`render.go:167,274,305,316,333,413,479,498,545,709,795`,
`shell.go`, `todo_rows.go`, `tool_rows.go`); `RenderHeader` calls `os.Getwd`
when `Workspace` is empty; `spaceBlocks` is applied twice for the agent view
(`agents_view.go:126` then `bodyView`).

### F2 — Polling replaces push, and fans out (PRD-002)

The SSE endpoint polls the store every 250 ms **per subscriber**
(`internal/api/stream.go:12,47-71`), and each tick does `ListEvents` plus
`GetTask`; there is no event notification channel. The TUI starts a new agent
poll every 1.2 s (`agents_state.go:35`), and each `agentPollMsg` schedules
`loadSubagents` + `loadHub(true)` (and `loadView` when viewing a live agent)
— `app.go:916-927`. Inbox polls every 2 s (`inbox.go:16`), shells every 1 s
(`bgshells.go:57`), animation ticks at 100–380 ms (`anim.go:13`). None of the
TUI polls is cancelled when idle; `needsPolling` keeps the loop alive while a
view is open or any entry is live (`agents_state.go:390-400`).

### F3 — List endpoints scan and deep-copy the whole store (PRD-003)

`Memory.ListTasks`/`ListSessions`/`ListAgents` iterate every record, clone
it, sort and only then apply `limit` (`internal/store/memory.go:358-388,
502-528, 175-198`). `ListEvents` scans the single global `m.events` slice for
every call — measured 19–25 µs at 1k events, 117–138 µs at 10k, 1.37–1.64 ms
at 100k — and `AppendEvent` deep-clones the event map and appends to the same
slice (`memory.go:532-575`). `ListEvents` also sorts results that are already
in seq order.

Several API handlers add their own all-task scan: `GET /v1/tasks/{id}/subagents`
(`routes_tasks.go:317-335`, the comment admits the store has no parent
filter), idempotency replay lookup `findTaskByKey` (`routes_tasks.go:175-186`),
session delete (`routes_sessions.go:214`), compaction's running check
(`routes_compact.go:52`), and `messenger.recipients` (`messenger.go:50-115`).
The hub client calls `ListTasks(nil)` + `ListSessions(nil)` every 1.2 s
(`agents_hub.go:89-161`), so the TUI downloads every task and session in the
daemon on each poll regardless of the hub being open.

### F4 — Autosave rewrites the entire store every 5 s (PRD-003)

The file-backed in-memory store calls `StartAutosave(ctx, 5*time.Second)`
(`internal/server/server.go:99`). `Save()` clones/snapshots every map,
filters finished tasks' `model.delta` events, and `json.Marshal`s the whole
snapshot (`memory_persist.go:128-181`). Measured: ~8–13 ms and 0.3 MB per
save at 1k events; 153–190 ms and ~4.9 MB at 10k events. Event volume grows
without bound while tasks live; every finished task keeps all non-delta
events forever.

### F5 — Runtime transcript persistence is synchronous and quadratic (PRD-004)

`Transcript.Size()` re-marshals the entire transcript with `MarshalIndent`
on every call (`internal/runtime/transcript.go:196-216`). The loop calls
`tr.Size()` at least once per turn (`loop.go:263,395`), and each turn also
calls `tr.Save()`, which marshals again, writes a temp file, `fsync`s the
file and the directory and renames (`transcript.go:142-193`). Measured: at
1,000 entries (~1.3 KiB each), `Size()` costs 97–170 ms and `Save()`
136–325 ms — on the model loop's critical path. `Prune()` calls
`sizeLocked()` once per removed entry and once per binary-search step
(`transcript.go:221-250`), so pruning is O(n²) marshals; `tools_task.go`
calls `Size()` again for the tool result.

### F6 — Context accounting marshals everything every turn (PRD-004)

`contextBreakdown(req)` `json.Marshal`s every tool schema and every tool
call individually to measure byte size (`internal/runtime/compact.go:201-224`
and `loop.go:400`), and the system prompt is rebuilt (including
`inGitRepo` statting parents and `loadTodos` reading `todo.json`) every turn
(`loop.go:326,604-640`). `transcriptMessages` deep-copies every entry on
every model call (`loop.go:888-902`, `transcript.go:107-115`).

### F7 — No true token streaming (PRD-005)

`model.Provider` exposes only `Complete(ctx, req) (*Response, error)`
(`internal/model/model.go:97-102`). Anthropic and Codex already read SSE
internally but fold the stream into one response before returning
(`anthropic.go:155-160`, `anthropic_stream.go:63-155`); OpenAI reads the
whole body. The runtime then emits `model.delta` events in 96-byte chunks
**after** the call returns (`loop.go:698-711`), and the TUI's working line
even documents that tokens arrive per model call (`app.go:2479-2483`). The
user waits for the full completion before seeing any text; long answers feel
stalled. Each chunk also becomes a stored event, which amplifies F3/F4.

### F8 — Main-thread work and copy costs in the TUI (PRD-006)

- `model` is 12.6 KB by value (includes `textinput.Model`, 5.2 KB). Every
  `Update` and `View` copies it; Bubble Tea calls `Update` on a value and
  receives a new value.
- `agentsLoadedMsg` runs `workspaceFiles` (`filepath.WalkDir`, up to 200
  entries) and `workspaceRepos` synchronously inside `Update`
  (`app.go:1089-1093`), stalling all input and rendering for the duration.
  `workspaceFiles`'s comment says it is bounded "so a large tree cannot stall
  the UI" — but it runs on the UI goroutine.
- Multi-rune key bursts are re-dispatched recursively one rune at a time
  (`app.go:339-351`), so a 20-char paste without bracketed paste runs 20
  full Updates, each followed by a View.
- Rendering is interleaved with state: markers (`\x00tools:`, `\x00err:`,
  `\x00agent:`) are substituted at View time, so state changes force
  re-scanning history; `m.answer` is appended to each `model.delta` and
  re-wrapped on every View.
- `refreshAgents` (`app.go:322`) is dead code with a no-op placeholder
  comment; `ListSessions(nil)` also downloads full session objects when only
  a count is needed.

### F9 — Subagent/hub fan-out (PRD-002, PRD-007)

`fetchAgentTree` walks the delegation tree depth-first and for each child
does `Subagents(parent)`, optionally `GetAgent` (cached per session only),
`GetTask` for resumed tasks, and `Events(task, after)` for live children
(`agents_state.go:316-378`). `fetchHubSessions` lists all tasks and all
sessions, then does `GetAgent` per missing agent (`agents_hub.go:89-161`).
The server's `/subagents` itself scans all tasks (F3). With N live agents the
poll cost is O(N) HTTP requests per 1.2 s, every one served by an O(total)
store scan.

### F10 — Code-quality observations (cross-cutting)

- State is mutated via free functions on `*model` across 16 files, making
  incremental-render invalidation impossible to reason about; a single
  mutation entry point (history append/edit notification) is a prerequisite
  for PRD-001.
- `docs/IMPLEMENTATION.md` contracts are still accurate; no API/wire change
  is needed for the early PRDs (they are internal), so `docs/api.md` and
  `docs/protocol.md` only change when a PRD says so.
- There are no committed benchmarks (`grep Benchmark` finds none). Every
  claim in these PRDs should be guarded by `go test -bench` as part of
  PRD-007.

## 3. Constraints and non-goals

- **Product**: do not prescribe workflow in the runtime; do not change the
  TUI's visual language (`docs/tui.md`); keep the minimal-harness philosophy
  and every invariant in `docs/ARCHITECTURE.md`.
- **Compatibility**: stored event streams and API JSON shapes stay valid;
  any response-shape addition is additive and documented in `docs/api.md`
  (and `docs/protocol.md` when wire format changes, e.g. PRD-005's streaming
  callback is Go-internal only, no wire change).
- **Tests**: no network in tests; `-race` clean; CI runs everything, local
  runs are targeted (R4).
- **Release**: every PRD branch merges to `dev`, then `main`; CI tags a patch
  release.

## 4. PRD map and suggested order

| PRD | Theme | Impact | Effort | Dependency |
| --- | --- | --- | --- | --- |
| 001 | Incremental, cached transcript rendering | very high | M | — |
| 002 | Push events and adaptive polling | high | M–L | 003 for push fan-out registry |
| 003 | Indexed store, paginated lists, incremental autosave | high | L | — |
| 004 | Transcript byte accounting and bounded persistence | high | M | — |
| 005 | True token streaming through providers | high (felt latency) | M | — |
| 006 | Off-main-thread work, style cache, lean model | medium | S–M | 001 |
| 007 | Benchmarks, budgets and regression gates | enabling | S | 001–006 |

Suggested landing order: **001 → 004 → 003 → 002 → 005 → 006 → 007**.
001 and 004 give immediate wins with no API change; 003 and 002 remove the
scaling cliffs; 005 improves perceived latency; 006 and 007 lock it in.

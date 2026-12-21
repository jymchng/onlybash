# PRD-033: Hub refresh without full scans

Status: proposed · Wave: 3 · Depends on: 032 · Enables: —

## Problem

The agents hub (`←` on an empty prompt) rebuilds itself from the whole store
on every refresh, and refreshes even when nobody is looking at it.

1. **Two full lists per refresh.** `fetchHubSessions` calls
   `ListTasks({"slim":"true"})` (`internal/tui/agents_hub.go:103`) and
   `ListSessions({"slim":"true"})` (`:139`), then groups them in the client
   (`:107-137`). Every subagent task is downloaded and discarded (`:113-115`),
   and every older task of a session is downloaded although only the newest
   is shown (`:124-125`).
2. **The directory filter runs after the download.** `HubDirectory` is applied
   to the returned rows (`agents_hub.go:110`, `:148`, `:169-171`), so a
   scoped hub still pays for every session on the machine. PRD-000 F3 noted
   the same pattern (`docs/prds/000-performance-study.md:80-82`); PRD-003
   added store indexes but not these filters.
3. **It refreshes when closed.** The notification reconciliation tick calls
   `m.loadHub(true)` unconditionally (`internal/tui/app.go:1016`), and so does
   the idle branch of the debounced note handler (`notes.go:72-74`). The agent
   poll path already checks `m.overlay != nil` (`app.go:1090`); the push path
   does not. With the hub closed during a run, the TUI still downloads the
   store every 15 s.
4. **A refresh can stack.** `loadHub` has no in-flight guard (unlike
   `loadSubagents`, which checks `m.loading`, `agents_state.go:305-311`), so a
   burst of notifications can start overlapping fetches.
5. **Agent names are re-copied per refresh.** `loadHub` clones the whole
   `agentNames` map before every request (`agents_hub.go:268-271`), and
   unknown agents are looked up one by one, sequentially (`:203-207`).

## Goal

A hub refresh costs O(visible conversations), not O(store), and does nothing
while the hub is closed.

## Non-goals

- Changing what the hub shows or how it groups rows (`hubSession.group`,
  `hubOrder` stay).
- A new `/v1/hub` endpoint: the hub keeps its display logic; the API gains
  generic list primitives (032).
- Caching responses across processes.

## Design

1. **Refresh only when visible.** `loadHub` returns nil when
   `m.overlay == nil`, except on the open path, which sets the overlay before
   loading. The two unconditional callers are fixed (`app.go:1016`,
   `notes.go:72-77`), so a closed hub costs nothing. A notification that
   arrives while the hub is open still refreshes it through the existing
   100 ms debounce (`notes.go:28-47`).
2. **One in-flight fetch.** Add `hubLoading bool` to the model, set when the
   command starts, cleared in `agentHubLoadedMsg`; a refresh while one is
   running is dropped (the next notification or tick picks up the state).
3. **Ask for what the hub draws** (using 032):
   - tasks: `roots=true&latest_per_session=true&slim=true` plus
     `project_dir=<HubDirectory>` when set;
   - sessions: `slim=true` plus the same `project_dir`.
   At most one task per session comes back, so the task payload is bounded by
   the session count (the hub's real size) instead of the task count. All
   sessions in scope still come back, so every conversation stays reachable;
   no limit is sent and no row is hidden.
4. **Fetch both lists at once.** The `tea.Cmd` runs the tasks and sessions
   requests concurrently and returns one `agentHubLoadedMsg`; today they are
   sequential round trips inside one goroutine (`agents_hub.go:102-139`).
5. **Share the name cache without cloning it.** Pass only the set of unknown
   agent ids, look them up with a small worker pool (4), and return the new
   names in the message; the model folds them into `m.agentNames`, as
   `subagentsLoadedMsg` already does (`app.go:1062-1066`).

## Alternatives

- **Poll the hub faster**: more load, not less.
- **Cache the hub list in the daemon**: invalidation would have to know every
  task and session mutation; the store already answers the narrow query
  cheaply.
- **Cap the list and hide old sessions**: loses the hub's purpose ("every
  conversation reachable", `agents_hub.go:165-174`).

## Compatibility

No visible change: the same rows, groups and order. The only difference is
fewer bytes fetched and no refresh while closed. An older server ignores
unknown query parameters, so the new filters simply do not narrow and the hub
falls back to today's full lists with no retry logic.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S33-1 | With the hub closed, a notification tick and an idle debounce issue no task or session request (counting `httptest` server) | `internal/tui/hub_refresh_test.go` |
| S33-2 | Seeded 10k tasks over 1k sessions: the hub request returns 1k task rows and the same `hubSession` set as the old full scan grouped by the same code | `internal/tui/agents_test.go` |
| S33-3 | Two notifications during one fetch start one request | `hub_refresh_test.go` |
| S33-4 | Agent names are fetched once across three refreshes | same |
| S33-5 | `HubDirectory=/p` includes `/p/x` and excludes `/project2` (prefix semantics match `routes_sessions.go:131-135`) | `agents_test.go` |
| S33-6 | Against a server that ignores the new parameters, the hub still renders every row (fallback is transparent) | `agents_test.go` |

## Acceptance

- New `BenchmarkHubRefresh` over a seeded store (10k tasks, 1k sessions):
  decoded bytes drop by at least 10× and the wall time by at least 5× against
  the current implementation, on the same machine and seed.
- The rendered hub for the seed is byte-identical before and after (golden
  test).
- An idle TUI with the hub closed makes no hub requests for 60 s (test with a
  counting server).
- `go test -race ./internal/tui ./internal/api ./internal/store` passes.

## Rollout

After 032 ships (the filters and `latest_per_session`). One PR in
`internal/tui`, with the golden test and benchmark; `docs/tui.md` gains one
line only if a user-visible nuance appears (none expected).

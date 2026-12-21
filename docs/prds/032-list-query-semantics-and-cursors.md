# PRD-032: List query semantics, complete filters and cursors

Status: proposed · Wave: 2 · Depends on: 003 · Enables: 033

## Problem

The list endpoints are the busiest read path (hub, panels, CLI), and their
query handling is inconsistent and, in one case, wrong.

1. **Bad query values are silently ignored.** `intQuery`, `int64Query` and
   `boolQuery` return the default on a parse error
   (`internal/api/handlers.go:92-128`). `?limit=abc` means "no limit" and
   `?alive=maybe` means "false". The rest of the API rejects invalid input
   with a 400 and a code (`decodeJSON` uses `DisallowUnknownFields`,
   `handlers.go:20-35`).
2. **`limit` is applied before the handler's project filter.** `listSessions`
   puts `limit` in the store filter (`routes_sessions.go:121`), then filters by
   `project_dir` in the handler (`:131-143`). The store has already truncated
   to the first N sessions (oldest first), so `?project_dir=/p&limit=50` can
   return fewer than 50, or nothing, while 50 matching sessions exist later in
   the store. `alive` is also filtered twice (store `memory.go:546`,
   `postgres.go:450`; handler `routes_sessions.go:137`) - harmless today, but
   two places to keep in agreement.
3. **Filters stop at the store boundary.** `SessionFilter` has no project
   filter and `TaskFilter` has no project or "top-level only" filter
   (`internal/store/store.go:31-51`), so the hub downloads every task and
   session and filters in the client (033). The documented `?label=k=v` filter
   on `/v1/agents` (`docs/api.md:17`) is never parsed by the handler
   (`routes_agents.go:127-131`), although both stores implement
   `AgentFilter.Label` (`memory.go:322`, `postgres.go:239`).
4. **`slim` is not slim.** For tasks it only clears `Result`
   (`routes_tasks.go:213-217`), leaving `input`, `execution`, `metadata`,
   `artifact_refs` and `idempotency_key` on every row. `docs/api.md:159`
   says "`slim=true` omits `result`", which is accurate but of little help.
5. **There is no way to continue a list.** Every list returns an array and a
   bare `limit` truncates it forever (`docs/api.md:126`, `:159`). PRD-003 §2
   proposed `?after_id=&limit=` keyset pagination; it was not implemented,
   so a client that needs more than one page cannot get it.

## Goal

One documented query grammar for every list route:

- invalid values are a 400 that names the parameter;
- every documented filter is applied in the store, before `limit`;
- `slim` is a defined projection;
- a full page returns a cursor for the next one.

## Non-goals

- Changing the default ordering (creation time, id) or the JSON list envelope.
- Server-side grouping for the hub (033 keeps display logic in the TUI).
- Caching or ETags.
- Changing what a task or session contains when `slim` is absent.

## Design

### 1. Strict query parsing

New helpers in `internal/api/handlers.go`:

```go
func queryInt(r *http.Request, name string, def, max int) (int, error) // 400 on junk, negative or > max
func queryBool(r *http.Request, name string, def bool) (bool, error)
func queryString(r *http.Request, name string) string
```

- `limit`: 0 (the default) keeps today's "all", but is capped at 1000; a
  larger value is a 400 rather than a silent truncation.
- `after_seq`, `wait`: as `limit`.
- `alive`, `slim`, `count`: `true`/`false` only; anything else is
  `400 invalid_request` with `parameter "alive": must be true or false`.
- Unknown query parameters stay ignored (forward compatibility).

### 2. Filters in the store

Add to `store`:

```go
type TaskFilter struct {
    …
    ProjectDir string // task metadata project_dir: that folder or below
    Roots      bool   // top-level tasks only (parent_task_id == "")
    // LatestPerSession keeps one task per session: the newest by
    // (created_at, id). Applied after the other filters, before Page and Limit.
    LatestPerSession bool
}
type SessionFilter struct {
    …
    ProjectDir string // workspace: that folder or below
}
type Page struct {            // keyset cursor, matching the (created_at, id) order
    AfterCreatedAt time.Time
    AfterID        string
}
// TaskFilter.Page, SessionFilter.Page *Page
```

- `Memory` applies each field in its existing loop before cloning and before
  `limit` (`memory.go:512-558`, `:682-731`).
- `Postgres` adds `workspace text` and `project_dir text` generated columns
  (`GENERATED ALWAYS AS (data->>'workspace') STORED` for sessions,
  `data->'metadata'->>'project_dir'` for tasks) with `text_pattern_ops` btree
  indexes, and extends the WHERE clauses (`postgres.go:443-472`, `:617-645`).
  `roots` is `parent_task_id = ''`, already indexed.
- The handler's duplicate `alive` and `project_dir` loops are deleted
  (`routes_sessions.go:131-144`); the response-only fields (`ControlSocket`,
  `PermissionMode`) keep their handler logic.
- `listAgents` parses every `?label=k=v` (repeated allowed) into
  `AgentFilter.Label`, and `?auto=false` sets `AgentFilter.ExcludeAuto`
  (skip agents labelled `auto=true`, 035); `limit` is applied after both.
- `latest_per_session=true` (`GET /v1/tasks`): after the other filters, keep
  the newest task of each session. `Memory` keeps a map session → newest while
  iterating; `Postgres` uses
  `SELECT DISTINCT ON (session_id) data … ORDER BY session_id, created_at
  DESC, id DESC` re-sorted by `(created_at, id)`, served by
  `tasks_session_created_idx` (`postgres.go:71`). It is a generic list
  primitive ("one row per group"), not a hub endpoint: display and grouping
  stay in the client (033).

### 3. `slim` as a projection

Documented in `docs/api.md`:

| Route | `slim=true` omits |
| --- | --- |
| `GET /v1/tasks` | `result`, `execution`, `artifact_refs`, `idempotency_key` |
| `GET /v1/sessions` | `endpoint`, `capabilities`, `resources` (as today) |
| `GET /v1/agents` | `system_prompt`, `sandbox`, `execution` |

`input` stays (the hub shows a brief from it) and `metadata` stays (the hub
needs `project_dir` and workflow labels). No parameter is renamed.

### 4. Keyset cursors

Every list route accepts `after=<cursor>` and returns

```json
{"tasks": [ … ], "next_cursor": "eyJ0IjoiMjAyNi0xMi0yMVQxMDoxMToxMloiLCJpIjoidHNrXy4uLiJ9"}
```

- The cursor is base64url of `{t: created_at RFC3339Nano, i: id}`: it needs no
  lookup, so a row deleted between pages does not break the next page.
- `next_cursor` is present only when the page is full (`len == limit`), and
  is omitted otherwise. Existing decoders read the named array and ignore
  the extra key (`internal/client/agents.go:160-169`, `:312-321`).
- Order is ascending for compatibility. An optional `order=desc` reverses the
  comparison for clients that page newest-first. A cursor carries its
  direction implicitly by the comparison it was created under; mixing `order`
  with a cursor from the other order is a 400.

## Alternatives

- **Return `X-Next-Cursor` as a header**: works, but the TUI's decoded struct
  would need a custom response type; a field beside the array is simpler and
  additive.
- **Offset pagination (`?offset=`)**: shifts under concurrent inserts and
  gets slower with depth; keyset matches the existing `(created_at, id)`
  order and indexes.
- **Filter `project_dir` in the handler but raise the store limit**: the
  handler would still scan everything, and the number returned would depend
  on how many rows the store happened to give.

## Compatibility

- Invalid query values now return 400 instead of being ignored. Documented
  in `docs/api.md` with a changelog entry.
- `limit > 1000` now returns 400; no in-repo caller passes more than 1000.
- New query parameters and the `next_cursor` field are additive.
- Postgres migration adds generated columns and indexes; `CREATE INDEX
  CONCURRENTLY` is left to the operator (documented in `docs/OPERATIONS.md`).

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S32-1 | `?limit=abc`, `?limit=-1`, `?limit=1001`, `?alive=maybe` return 400 naming the parameter, on every list route | `internal/api/api_test.go` |
| S32-2 | With 100 sessions outside `/p` older than 50 inside it, `?project_dir=/p&limit=50` returns all 50 (fails today) | `internal/api/api_test.go` |
| S32-3 | `?alive=true&limit=1` still returns the one alive session after the handler's duplicate filter is removed | same |
| S32-4 | Paging with `limit=2&after=…` over 5 tasks returns all 5 once, in order; deleting the last item of a page does not break the next page | same |
| S32-5 | `slim=true` task rows omit the four fields and keep `input`/`metadata` | same |
| S32-6 | An old client decoder still parses a response with `next_cursor` | `internal/client` test |
| S32-7 | `roots=true` returns no subagent tasks; combined with `project_dir` and `order=desc` it returns the newest top-level task of a project first | `internal/store/memory_test.go` |
| S32-8 | Postgres returns the same rows as Memory for the same filters and pages | `internal/store/postgres_test.go` (skips without `ONLYBASH_DB_URL`) |
| S32-9 | `latest_per_session=true` returns one task per session, the newest, after `roots` and `project_dir`; a session with no matching task is absent | `internal/store/memory_test.go` |
| S32-10 | `?label=auto=true&label=auto_kind=cli` returns only matching agents, and `limit` applies after the filter; `?auto=false` excludes them | `internal/api/api_test.go` |

## Acceptance

- Over a seeded store (10k tasks, 1k sessions), the query 033 needs
  (`roots=true&latest_per_session=true&project_dir=/p&slim=true` plus the
  project's sessions) returns the same hub rows as today's full scan, checked
  by a property test that groups both result sets with the existing TUI code.
- The S32-2 regression fails on `dev` and passes after.
- No list endpoint returns more than its `limit`, and a full page always
  comes with `next_cursor`.
- `docs/api.md` documents every parameter and the cursor grammar; `go vet`
  and `go test -race ./internal/api ./internal/store ./internal/client`
  pass.

## Rollout

Store filters and Postgres columns first, then the handler cleanup, then
cursors and the strict parser (the one behaviour change). The TUI keeps its
current calls until 033 switches them; the default `limit=0` keeps every
existing response the same size except `slim`.

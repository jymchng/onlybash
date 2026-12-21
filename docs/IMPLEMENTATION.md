# Implementation contract

This file is the coordination spec for parallel implementers. Each workstream
owns a disjoint set of files. Do not edit files outside your workstream, do not
edit `go.mod`, and do not edit `cmd/onlybash/main.go` (integration wiring is done by
the orchestrator).

Shared, already-written and frozen:

* `internal/core` — domain model, `TaskState`, AMP `Message`, `NewID`, ids.
* `internal/config` — environment configuration.
* `internal/store/store.go` — `store.Store` and the sub-interfaces.
* `internal/fabric/fabric.go` — `fabric.Fabric`, `Transport`, `Registry`.
* `internal/runtime/runtime.go` — `runtime.Engine`, `Config`, `Meter`, errors.
* `internal/sandbox/sandbox.go` — `Executor`, `ExecRequest`, `Policy`.
* `internal/model/model.go` — `Provider`, `Request`, `Response`, `Usage`.
* `internal/api/api.go` — `Deps`, `Server`, `TaskExecutor`.

## Required constructors (exact names)

Other packages will call these; do not rename.

```go
// internal/store
func NewMemory() *Memory
func OpenPostgres(ctx context.Context, dsn string) (*Postgres, error)
var _ Store = (*Memory)(nil)
var _ Store = (*Postgres)(nil)

// internal/model
func NewFromConfig(cfg ProviderConfig) (Provider, error) // selects by cfg.Name
type ProviderConfig struct { Name, Model, APIKey, BaseURL string; HTTPClient *http.Client }
func NewFake(script []FakeTurn) *Fake        // deterministic, no network
type FakeTurn struct { Text string; ToolCalls []ToolCall; Usage Usage; Err error }

// internal/sandbox
func NewLocal(p Policy) *Local
func NewDocker(p Policy) (*Docker, error)
func NewNoop() *Noop

// internal/fabric
func New(cfg Config, st store.Store) (Fabric, error)  // cfg.Transport selects memory|nats
func NewMemoryTransport() Transport
func NewNATSTransport(url, machineID string) (Transport, error)

// internal/runtime
func NewEngine(opts Options) *EngineImpl
func NewMeter(exec core.ExecutionConfig, startedAt time.Time) *BudgetMeter
func NewWorkspace(root, sessionID string) (*Workspace, error)

// internal/api
// newServer/mountRoutes already declared in routes.go; implement the handlers.
```

## Behavioural requirements

### store

* `Memory` is fully concurrent (one `sync.RWMutex`), deep-copies on read and
  write so callers cannot mutate stored state.
* `Postgres` uses `database/sql` with `github.com/lib/pq`, creates its schema idempotently on open
  (`CREATE TABLE IF NOT EXISTS ...`), and implements the same semantics.
* `CompareAndSwapTask` must be atomic: update only where
  `state=$expected AND version=$version`, bump `version`, else `ErrConflict`.
* `ClaimIdempotency` is atomic; a key is present at most once until its TTL.
* `ExpireSessions` marks `offline` where `lease_expiry < now` and returns IDs.
* `Get*` on a missing row returns `ErrNotFound` (wrap `sql.ErrNoRows`).
* Tests: table-driven, `t.Parallel()`, no network. PostgreSQL tests skip unless
  `ONLYBASH_TEST_DB_URL` is set.

### model

* `Anthropic` uses the Messages API (`POST /v1/messages`), maps tool calls from
  `tool_use` blocks and tool results to `tool_result` blocks, reads
  `usage.input_tokens`/`output_tokens`.
* `OpenAI` uses chat completions (`POST /v1/chat/completions`), supports
  `tools`/`tool_calls`, works against any OpenAI-compatible base URL.
* `Fake` returns scripted turns in order, records requests, returns `Err` when a
  scripted turn fails, and never touches the network.
* Both HTTP providers honour `ctx`, return `ErrRateLimited` on 429 and
  `ErrContextOverflow` on 400 with a context-length message, and cap retries at
  3 with exponential backoff on 5xx/429.

### sandbox

* `Local` runs `/bin/sh -c` with `exec.CommandContext`, sets `Dir` inside the
  workspace, uses a process group so timeouts kill children and caps output at
  `MaxOutput` (truncate, set `Truncated`). It no longer scans command arguments
  for absolute paths outside the workspace — bash can read and write any host
  path the daemon can. The working directory is still confined to the workspace
  unless `AllowHostFS` (forced on in bypass permissions mode). `Docker` keeps
  full workspace confinement.
* `Docker` runs `docker run --rm -i -v <workspace>:/workspace -w /workspace`
  with `--cpus`, `--memory`, `--pids-limit`, and `--network none` when network
  is disabled. Returns an error at construction if `docker` is absent.
* `Noop` refuses all execution with `ErrDenied` (used for the `none` executor).
* Path resolution helper: `ResolvePath(root, rel)` rejects `..` escapes.
* Tests for Local only (Docker tests skip when docker is unavailable).

### fabric

* Registry is backed by `store.Store` for durable registrations, with an
  in-memory index for O(1) resolution; leases default to `cfg.LeaseTTL`.
* Resolution order for a `Party`: exact session id → agent id (pick live
  session, prefer `idle`/`running`, then most recent heartbeat).
* `Send` validates the envelope, honours `delivery.expires_at`, enforces
  `MaxHops`, claims idempotency by `IdempotencyKey` (default `MessageID`) for
  `cfg.DedupTTL`, resolves the destination, then publishes.
* Memory transport: per-subject buffered channel, non-blocking send returning
  `ErrQueueFull`; handler runs in the caller's goroutine for determinism in
  tests, or a worker goroutine if `async` is set on the transport.
* NATS transport: `Publish` goes to `agent.session.<id>.inbox`; durable mode
  uses JetStream with a durable pull consumer and explicit ack; best-effort uses
  core NATS. Wildcard broadcast subscription supported.
* `Receive` subscribes the session inbox and wraps the handler so retries are
  visible in tests (retry 3× on handler error, then drop).
* `Sweep` delegates to `store.ExpireSessions` and prunes the in-memory index.
* Tests: memory transport only; NATS tests skip when no server is reachable.

### runtime

This is the heart. Requirements:

* `prompt.go`: `BuildSystemPrompt(cfg PromptContext) string` producing a
  system prompt modelled on Claude Code's sections (see `docs/prompts.md`):
  identity, care and tool-use guidance, workspace, one-line tool list, timeout handling ("you may choose a timeout per command"), memory
  guidance ("transcript.json is editable; keep what matters"), resource report,
  and the autonomy mode. No workflow, no numbered plan, no "always do X".
* `transcript.go`: `Transcript` type backed by `transcript.json`; append, load,
  save atomically (temp file + rename); the model may rewrite it via the
  `transcript` tool.
* Tools (all dispatched from one registry, all JSON-schema'd):
  `bash`, `task` (delegate), `finish` (optional in
  guided mode only). Bash takes `command`, optional `timeout_seconds`, optional
  `background`.
* The loop: model turn → execute tool calls → append results → meter → event →
  checkpoint every N turns (default 5) and after every tool error → repeat.
  Stops on: assistant message with no tool calls (final answer), `finish` call,
  budget error, max turns, cancellation, pause.
* Tool output is truncated to `MaxToolOutput` bytes with a clear marker and the
  remaining byte count, so the model can choose to read less or pipe to a file.
* Every state change emits a `core.Event` through `cfg.Events`.
* Checkpoints include turn number, resource snapshot, transcript/workspace refs.
* Pause/Resume/Cancel are safe for concurrent use (`atomic.Bool` + mutex).
* Approval gate is consulted for commands matching the policy
  (`rm -rf`, `sudo`, writes outside workspace, network when disabled). On
  denial, the tool result says the action was denied and why; the model can
  adapt — the run does not fail.
* Tests: fake provider scripts covering happy path, tool use, budget exceeded,
  max turns, cancellation, approval denial, transcript pruning, checkpoint
  written.

### api

* Implement the full route table from `docs/api.md` in
  `internal/api/routes_agents.go`, `routes_tasks.go`, `routes_sessions.go`,
  `routes_approvals.go`, `routes_artifacts.go`, `routes_fabric.go`, and a
  `handlers.go` with shared decode/validate helpers.
* `mountRoutes` in `routes.go` may be edited by this workstream only.
* Strict JSON: reject unknown fields (`DisallowUnknownFields`), require
  `Content-Type: application/json` for bodies, and bound bodies at 4 MiB.
* Return codes: `400` invalid, `401` unauth, `404` missing, `409` conflict or
  illegal transition, `422` semantically invalid, `202` task accepted.
* `POST /v1/agents/{id}/tasks` creates the task, calls `s.Exec(ctx, taskID)` if
  set (launching asynchronously), and returns `202` with `task_id` and `state`.
* `Idempotency-Key` header on task submission returns the original task.
* SSE endpoint writes `data: <json>\n\n` per event and closes on terminal state
  or client disconnect; sends `event: ping` comments every 15s.
* Optimistic concurrency: `PATCH` and cancel accept `version`; mismatch → 409.
* Tests: `httptest` with the memory store and a stub executor; cover CRUD,
  transitions, auth, idempotency, SSE (read a few frames then cancel).

### tui / cli

* `internal/client`: typed HTTP client for every endpoint in `docs/api.md`,
  with `WithToken`, context-aware calls and typed errors (`*APIError`).
* `internal/tui`: Bubble Tea program implementing the visual language in
  `docs/tui.md` exactly — header block, `❯` prompt, `●` messages, status line,
  cost line, input frame, footer with mode chip, `⏵⏵ auto mode on`. Streams SSE
  events. `NO_COLOR` and non-TTY fall back to plain text.
* `cmd/onlybash/cli_agent.go`, `cli_task.go`, `cli_session.go`, `cli_run.go`,
  `cli_chat.go`: cobra-free (use `flag` or a tiny dispatcher) subcommand
  implementations returning exit codes. `main.go` is provided by the
  orchestrator and calls `runCLI(args []string) int`.
* The TUI must never write ANSI to a non-TTY; `onlybash task watch` uses plain
  line output when piped.

## Integration

The orchestrator writes `internal/server/server.go` (assembly) and
`cmd/onlybash/main.go` (subcommand dispatch → the `runCLI` provided by the CLI
workstream), then runs the full gate:

```sh
gofmt -l . && go vet ./... && go build ./... && go test -race ./...
```

# What each package has to keep

Rules that other packages, clients or stored data rely on. How the packages fit
together is in [ARCHITECTURE.md](ARCHITECTURE.md); how to add a tool, provider,
transport or executor in [EXTENDING.md](EXTENDING.md). The interfaces:

| Interface | File |
| --- | --- |
| `store.Store` | `internal/store/store.go` |
| `fabric.Fabric`, `Transport`, `Registry` | `internal/fabric/fabric.go` |
| `runtime.Engine`, `Config`, `Meter` | `internal/runtime/runtime.go` |
| `sandbox.Executor`, `Policy` | `internal/sandbox/sandbox.go` |
| `model.Provider`, `StreamingProvider` | `internal/model/model.go` |
| `api.Deps`, `TaskExecutor` | `internal/api/api.go` |

## store

* `Memory` copies on read and write, so a caller cannot change what is stored.
* `Postgres` makes its schema when it is opened, as often as you like, and behaves
  like `Memory`. Driver: `database/sql` with `github.com/lib/pq`.
* `CompareAndSwapTask` is atomic: it updates only where state and version are the
  expected ones, adds one to the version, and else returns `ErrConflict`.
* `ClaimIdempotency` is atomic: one caller gets a key until its time is over.
* `Get…` of something that is not there returns `ErrNotFound`.
* The tests against PostgreSQL run when `ONLYBASH_TEST_DB_URL` is set, as in CI.

## model

* A provider honours `ctx`, sends a request again after 429, 5xx and broken
  connections, and returns `ErrRateLimited` or `ErrContextOverflow` when that is why it
  gave up. The numbers are under
  [Limits](configuration.md#limits-execution-workflow-and-safety-bounds).
* Text of a stream that broke is taken back (`StreamHandler.Restart`).
* `Fake` returns scripted turns and never uses the network.

## sandbox

* `Local` starts commands in a process group of their own, so that a timeout ends the
  children too. Output over `MaxOutput` is cut and `Truncated` is set.
* `NewConfined` is `Local` with the kernel's limits. What it cannot enforce makes the
  run fail before a command starts.
* `Docker` mounts the workspace at `/workspace` and sets the limits for processor,
  memory, processes and network. Without `docker` its construction fails.
* `Noop` refuses everything with `ErrDenied` (executor `none`).

## fabric

* A destination is looked for by session id, then by agent id among its live sessions.
* `Send` checks the envelope, `delivery.expires_at` and the number of hops, claims the
  idempotency key, finds the destination and publishes.
* A full queue is `ErrQueueFull`; nothing waits.
* A handler that fails is tried three times, then the message is dropped.
* The wire format is [protocol.md](protocol.md).

## runtime

* A turn of the loop: ask the model, run its tool calls, append the results, count the
  usage, send events. A checkpoint follows every five turns and each tool error.
* A run ends with an answer without tool calls, a turn-ending tool, a limit, an error or
  a cancellation.
* The system prompt describes the environment and gives guidance. It prescribes no
  workflow ([prompts.md](prompts.md)).
* `transcript.json` is replaced as a whole, never written in place.
* What a rule, a mode, a hook or a person refuses is a tool result with the reason, so
  that the model can go on in another way.
* `Pause`, `Resume` and `Cancel` may be called from any goroutine.
* Patterns are made with `lazyregexp.New`, not `regexp.MustCompile`, and files of a
  person are written with `disk.Overwrite`.

## api

* JSON with an unknown field is refused, and so is a body over 4 MiB.
* Codes: 400 invalid, 401 no token, 404 not there, 409 conflict, 422 not possible, 202
  accepted and going on.
* Submitting a task returns at once. The same `Idempotency-Key` returns the same task.
* A stream of events ends with the task or the client, and sends a ping every 15 s.
* Every route is in [api.md](api.md).

## Terminal client and CLI

* `internal/client` is the only way to the API; its errors are `*APIError`.
* A subcommand is a function in `subcommands` (`cmd/onlybash`) that returns the exit code.
* Nothing writes colours or control sequences to an output that is no terminal.
* What goes into the TUI's history has unbroken lines; the window breaks them
  ([tui.md](tui.md#searching-the-transcript)).

The help texts, the flags and the routes are pinned in golden files
(`testdata/inventory*.golden`). After a change that is meant, run that test with `-update`
and look at the difference.

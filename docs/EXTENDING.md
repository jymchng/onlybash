# Extending OnlyBash

Three extension points matter: tools, providers and transports. All three follow
the same rule — add capability, do not add workflow.

## Add a tool

Tools live in `internal/runtime`. A tool is a name, a JSON schema and a function
that receives decoded arguments.

```go
type Tool struct {
    Name        string
    Description string
    Schema      map[string]any          // JSON Schema for the arguments
    Run         func(ctx context.Context, raw json.RawMessage) (any, error)
}
```

Register it in the tool registry built by `newToolRegistry`. Keep the set small:
the harness's advantage is that the model composes general tools rather than
picking from a long menu. Before adding a tool, ask whether a shell command can
do it — usually it can.

Return values must be JSON-marshalable. Errors should be *informative results*
where the model can recover (e.g. "file not found; here are the files that do
exist"), not opaque failures.

## Add a model provider

Implement `model.Provider`:

```go
type Provider interface {
    Name() string
    Complete(ctx context.Context, req Request) (*Response, error)
}
```

Map the provider's wire format onto `Request`/`Response`:

* assistant text → `Response.Message.Content`
* tool requests → `Response.Message.ToolCalls` (`ID`, `Name`, `Arguments` JSON)
* usage → `Response.Usage`
* stop reason → `Response.StopReason`

Then register it in `model.NewFromConfig`. Providers should retry transient
failures (429, 5xx) with backoff and surface `ErrRateLimited` /
`ErrContextOverflow` for the runtime to react to.

## Add a transport

Implement `fabric.Transport`:

```go
type Transport interface {
    Name() string
    Publish(ctx context.Context, e core.Endpoint, m *core.Message) error
    Subscribe(ctx context.Context, e core.Endpoint, h Handler) (Subscription, error)
    Close() error
}
```

Requirements:

* Publish to the endpoint's address (inbox subject, socket path, gRPC method).
* Deliver at least once. Duplicates are handled above you by the fabric's
  idempotency claim.
* Return `ErrQueueFull` rather than blocking when backpressure applies.
* Support a broadcast subject with a trailing wildcard if your transport can.

Unix Domain Sockets are the natural next transport: one socket per session under
`/run/onlybash/`, plus a router socket. gRPC fits the control plane (registration,
health, streaming) better than the data plane.

## Add an executor

Implement `sandbox.Executor` (`Name`, `Exec`, `WriteFile`, `ReadFile`, `Close`).
A new executor should enforce the same `Policy`: working-directory confinement
(`AllowHostFS` lifts it; the local executor no longer scans command arguments,
the Docker executor confines the whole filesystem), network switch,
CPU/memory/PID limits, environment allow-list. If it cannot enforce a
policy field, it must refuse or report, never ignore it silently: return an
error at construction, or list the field in `sandbox.Unenforced`, as the plain
local executor does for the network switch and the resource limits (a limit
set on an agent then emits a `sandbox.unenforced` event).

`sandbox.NewConfined` is the local executor with every command confined by the
kernel (PRD-060). It starts the running program again as a helper, so a binary
that embeds the server must call `sandbox.RunHelper(os.Args[2:])` first thing
in `main` when `os.Args[1]` is `sandbox.HelperArg`, and pass
`sandbox.HelperCommand()` as `server.Options.SandboxHelper`. Without that option
a run whose settings ask for the sandbox fails. An executor whose policy should
also bind the `read`, `write` and `edit` tools implements `sandbox.FileGuard`.

Code that writes a file of the person's uses `disk.Overwrite` (or `disk.Swap`
for a finished temporary file), never `os.WriteFile`: a full disk or a crash
then does not cost them what the file held. Links, permissions, owner and
attributes stay. Where a new file cannot take the old one's place, it is
written in place after a copy beside it (`.onlybash-….tmp`); that copy is only
left behind by a crash or when the file could not be put back.

## Where the philosophy lives

If you are tempted to add any of the following, you are probably fighting the
design:

| Temptation | Instead |
| --- | --- |
| A `plan` tool that forces a plan first | Let the model write a plan into a file if it wants one. |
| Automatic transcript summarisation every N turns | Expose the transcript as a file and a tool; let the model decide. |
| A fixed 30s command timeout | Let the model pass `timeout_seconds`; cap only at the run budget. |
| A `search` tool, `read` tool, `grep` tool, `list` tool | One `bash` tool. |
| Passing the parent's credentials to a delegate | Give the child its own agent configuration and scope. |
| Blocking tool calls on human approval by default | Record an approval request; let the model work on something else where possible. |

## Tests

Every extension point has a fake: `model.NewFake`, `sandbox.NewLocal` against a
temp dir, `fabric.NewMemoryTransport`, `store.NewMemory`. Tests must not need
network access or a running server.

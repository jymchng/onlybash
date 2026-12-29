# OnlyBash — architecture

OnlyBash is a Go implementation of **Autonomous Agent Infrastructure (AAI)**: an
Agent API that standardises how agents are created, discovered, invoked and
coordinated, wrapping a **model-first** runtime that leaves strategy, tool use,
timeouts and working-memory management to the model, while the infrastructure
enforces sandboxing, budgets and audit.

> Standardise how agents communicate, but do not standardise how they think or
> execute.

The design follows three PRD documents that live in the project history:

1. *The Bitter Lesson Comes to Agent Harnesses* — the minimal harness.
2. *Autonomous Agent API* — the API + runtime + infrastructure layering.
3. *Distributed Agent Session Fabric (DASF)* — session communication.

## Layers

```
┌──────────────────────────────────────────────────────────────┐
│  Agent API (chi)   /v1/agents /v1/tasks /v1/sessions ...      │
├──────────────────────────────────────────────────────────────┤
│  Agent runtime     model loop · Bash tool · transcript file   │
│                    resource meter · checkpoints               │
├──────────────────────────────────────────────────────────────┤
│  Session Fabric    AMP envelope · registry · transports       │
│                    (memory, NATS JetStream) · leases          │
├──────────────────────────────────────────────────────────────┤
│  Infrastructure    sandboxed exec · store (memory/PG)         │
│                    artifacts · approvals · audit events       │
└──────────────────────────────────────────────────────────────┘
```

The **API** is the external management and communication layer. The **runtime**
is the autonomous execution layer. **Infrastructure** owns security and
durability. The model owns strategy. No layer prescribes a workflow.

## Packages

| Package | Responsibility |
| --- | --- |
| `internal/core` | Domain model: agent, session, task, states, AMP envelope. |
| `internal/model` | Model provider abstraction (Anthropic, OpenAI-compatible, ChatGPT, fake). |
| `internal/runtime` | Model loop, tools, permission rules, workspace, transcript, meter, checkpoints. |
| `internal/sandbox` | Execution: local process, local process confined by the kernel (PRD-060), or Docker. |
| `internal/fabric` | DASF: registry, transports, at-least-once routing, heartbeats. |
| `internal/workflow` | Workflow runs (PRD-018): phases as tasks on one session, per-task turn tools, the driver; `goalflow` is goal-max's state machine, tools and goal list; `script` runs a JavaScript workflow in a process of its own (`script/engine`, PRD-081). |
| `internal/snapshot` | File snapshots per turn in a private git repository per project, and restoring them (PRD-059). Never writes the project's `.git`. |
| `internal/store` | Persistence interface + memory and PostgreSQL implementations; the per-user daemon keeps each session's events in `$ONLYBASH_DATA_DIR/sessions/<id>/events.jsonl` with a bounded stream-frame tail (PRD-029). |
| `internal/api` | HTTP/JSON Agent API, SSE event stream, auth, error model. |
| `internal/server` | Assembles the rest: executor, delegation, spawned sessions, schedules, hooks, cleanup. |
| `internal/config` | Settings files, environment, providers. `internal/envvar` lists every variable. |
| `internal/daemon` | The per-user daemon: lock file, control key, saved state. |
| `internal/hooks`, `internal/skills`, `internal/plugins`, `internal/mcp`, `internal/agentdefs` | Hooks, skills and commands, plugins, MCP servers, agent files. |
| `internal/remote`, `internal/ctlsock` | Sessions on other machines; the control socket of each session. |
| `internal/client` | Typed HTTP client that the CLI and the TUI use. |
| `internal/tui` | Interactive terminal client styled after Claude Code. |
| `internal/webui` | The page of the browser UI: plain files, embedded, served with a strict Content-Security-Policy ([web.md](web.md)). |
| `cmd/onlybash` | Single binary: the terminal client, the server and every subcommand ([reference.md](reference.md)). |

## Key invariants

**Agent ≠ session.** An agent is logical identity and configuration. A session
is one execution instance on one machine. One agent may have many sessions. An
agent's identity never depends on a machine address, so sessions can restart or
migrate.

**Autonomy is bounded by infrastructure, not by prompting.** The model may pick
tools, write scripts, choose timeouts and prune its transcript. It cannot exceed
CPU/memory limits, reach the network when disabled, or spend past its budget.
The Docker executor confines paths to the workspace. The local executor does not,
unless the [command sandbox](configuration.md#command-sandbox) is on: then the kernel
limits where a command may write and whether it has a network.

**Memory is not operational state.** `transcript.json` is model-editable working
memory. Task state, permissions, checkpoints and artifact references live in the
store and are never derived from the transcript. A model may summarise away its
history without breaking recovery. User and project Markdown instructions
are loaded separately; those for some files or folders only come with the result of the
first command that uses such a file. Learned project notes are scoped to a local checkout
and carry across sessions independently of the transcript.

**At-least-once, not exactly-once.** Messages carry an idempotency key; handlers
claim it before applying side effects. Task state changes are compare-and-swap
on `(state, version)`. Recovery is checkpoint + replay, not magic.

**Artifacts by reference.** Large payloads go to storage; the fabric carries URI
references and checksums.

**Delegation only narrows.** A subagent spawned by the `task` tool is a clone of
its parent with an unlimited run (`Unlimited: true`, all run limits `0`), its
own task and session, in a git project its own worktree, and a cap on recursion.
It does not see the parent's transcript, and it inherits its restrictions: the
permission mode, `--disallowedTools`, `--tools`,
`--bare`, `--setting-sources`, the MCP selection and a workflow phase's
permission ceiling bind the child too
(`internal/server/delegator.go`, limits in `docs/configuration.md`).

## Task state machine

```
CREATED ─▶ ACCEPTED ─▶ RUNNING ─┬─▶ WAITING_FOR_APPROVAL ─┐
                                ├─▶ WAITING_FOR_AGENT ────┤
                                ├─▶ RECOVERING ───────────┤
                                └─▶ COMPLETED | FAILED | CANCELLED
```

`internal/core.TaskState.TransitionTo` is the single source of truth for legal
edges; both the API and runtime validate through it.

## The model loop

```
build system prompt (environment, tools, context, resources)
  └─▶ transcript.json (editable)  ──▶ model turn
                                   ──▶ tool calls: bash, task, web_search, …
                                   ──▶ results appended to transcript
                                   ──▶ meter updated, budget checked
                                   ──▶ checkpoint persisted
                                   ──▶ repeat until final answer, budget, or cancel
```

There is no fixed plan-search-write-validate pipeline. The system prompt states
the environment and constraints and gives guidance on judgement and care; the
model decides everything else. [prompts.md](prompts.md) lists every prompt.

## Autonomy modes

| Mode | What changes |
| --- | --- |
| `guided` | More explicit system guidance, a `finish` tool, smaller default timeouts. |
| `adaptive` | Model chooses tools and workflow within limits. |
| `autonomous` | Full control of execution order, context pruning and delegation. |

The same external API serves all three; only the runtime's scaffolding differs.
What needs a person's yes is decided by the [permission mode](configuration.md#permissions),
not by this.

## Security boundaries

* Permission rules, permission modes, hooks and folder trust, checked before each
  tool call.
* The command sandbox of the local executor, off by default (Linux).
* Per-session workspace directory. The Docker executor confines paths to it. In the
  per-user daemon commands run in the project's folder and can reach what you can.
* Docker executor with CPU, memory and PID limits, network on/off.
* Commands see the environment without credentials
  ([which](configuration.md#what-commands-see-of-your-environment)).
* Token, cost, runtime and turn budgets enforced by the meter.
* Delegation grants no inherited privileges — a child session gets its own
  scoped agent configuration.
* Every state change is recorded as an event for audit.

See [api.md](api.md) for the HTTP surface and [protocol.md](protocol.md) for the
AMP wire format.

## Package dependency graph

```
cmd/onlybash ──▶ internal/server ──▶ internal/api
                    │            └──▶ internal/store, internal/fabric
                    ├──▶ internal/runtime ──▶ internal/model, internal/sandbox
                    ├──▶ internal/fabric ──▶ internal/store
                    ├──▶ internal/store
                    └──▶ internal/config

internal/core  (leaf: every package depends on it)
internal/client ◀── internal/tui, cmd/onlybash CLI
```

`core` has no dependencies outside the standard library. `server` is the only
package that knows how to assemble everything; everything else receives its
collaborators through constructors.

## Request path for one task

```
POST /v1/agents/{id}/tasks
   │  validate + create task (state CREATED)
   │  transition ACCEPTED, persist, return 202
   ▼
server.Executor.Run ──▶ goroutine
   ├─ ensureSession: create session row + fabric registration
   ├─ transition RUNNING
   ├─ materialise workspace (<data>/sessions/<ses>/{workspace,memory,artifact}; images/ holds what view_image showed and what was pasted)
   ├─ choose executor (local | docker | none)
   ├─ snapshot the project's files (top-level turns; again once the turn was reported as over)
   └─ runtime.Engine.Run
         ├─ model turn ──▶ tool calls ──▶ sandbox.Executor
         ├─ meter.Add(...)  (tokens, cost, wall time)
         ├─ Events ──▶ store.AppendEvent ──▶ SSE stream
         ├─ Checkpoints ──▶ store.PutCheckpoint
         └─ finish ──▶ COMPLETED | FAILED | CANCELLED
```

The API never blocks on execution. Cancellation flows from
`POST /v1/tasks/{id}/cancel` to `Executor.Cancel`, which cancels the runtime
context; the runtime stops at the next safe point and the task ends
`CANCELLED`.

## Failure behaviour

| Failure | Behaviour |
| --- | --- |
| Model provider error | Task `FAILED` with the provider error; retries for 429, 5xx and broken connections happen before that, in the provider. [`fallbackModel`](configuration.md#when-the-model-is-not-available-fallbackmodel) may take over. |
| Budget exceeded | Run stops; task `FAILED` with `budget exceeded`; the partial transcript and checkpoint remain. |
| Sandbox timeout | Tool result reports the timeout; the model may choose to retry, background the work, or change approach. |
| Approval denied | Tool result explains the denial; the run continues so the model can adapt. |
| Server crash mid-task | With PostgreSQL the task remains `RUNNING`; on restart it can be resumed from the latest checkpoint (`POST /v1/tasks/{id}/resume`). The per-user daemon marks it `FAILED` and never starts it again (see OPERATIONS.md). |
| Panic in a run, a tool call or a request | Only that run, call or request fails; the stack goes to `~/.onlybash/crashes/`. |
| Session lease expiry | Session becomes `offline` and drops out of agent resolution; tasks addressed to that agent resolve to another live session or fail `NO_ROUTE`. |

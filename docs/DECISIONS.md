# Design decisions

Short records of choices that are easy to revisit and expensive to get wrong.
Format: context, decision, consequences.

## ADR-001: Go instead of Python/FastAPI

**Context.** The PRD's suggested stack was FastAPI + Python. The repository is a
Go project with Go tooling already in place.

**Decision.** Implement in Go with `chi` for HTTP and the standard library
everywhere else.

**Consequences.** One static binary, no runtime dependency, cheap concurrency for
the fabric and per-task goroutines, `-race` testing. We lose the Python
ecosystem for ad-hoc analysis inside the server, but the agent itself has a shell
for that. The API shape is unchanged.

## ADR-002: Task-level goroutines, not a worker pool

**Context.** Tasks must run asynchronously and be cancellable.

**Decision.** Each task runs in its own goroutine owned by `server.Executor`,
with a cancel func tracked in a map. Budgets and the runtime loop bound
concurrency in practice.

**Consequences.** Simple cancellation and no queuing policy to tune. A public
deployment with many concurrent tasks should add an admission queue and a
concurrency cap; the interface (`TaskExecutor`) already allows that swap.

## ADR-003: Transcript is model-owned; checkpoints are infrastructure-owned

**Context.** The runtime gives the model the ability to rewrite its own context.

**Decision.** `transcript.json` is writable by the model through the
`transcript` tool. Checkpoints, task state and budgets never derive from it.

**Consequences.** A model that summarises too aggressively loses nothing that
matters for recovery; a model cannot fake completion by editing history.

## ADR-004: At-least-once delivery with idempotency keys

**Context.** Exactly-once messaging is impractical across NATS, UDS and gRPC.

**Decision.** Every AMP message carries an idempotency key (default
`message_id`). Handlers claim it before side effects. Task changes use
compare-and-swap on `(state, version)`.

**Consequences.** Replays are safe. Handlers must be written for replay, and the
store must provide atomic claims — both are enforced by interfaces.

## ADR-005: Memory store first, PostgreSQL by configuration

**Context.** Local development must work with zero infrastructure; production
needs durability.

**Decision.** `store.Memory` is the default; `ONLYBASH_DB_URL` selects PostgreSQL.
Both implement the identical interface and are tested with the same suite.

**Consequences.** No hidden state in the memory store's shape. The PostgreSQL
implementation cannot drift from the contract without failing the shared tests.

## ADR-006: Sandbox policy enforced, not prompted

**Context.** The model runs arbitrary shell commands.

**Decision.** The executor — not the system prompt — enforces working-directory
confinement, network, and resource limits. The local executor no longer scans
bash command arguments for host paths (owner decision, P81: "remove all
limits"); its working-directory confinement is lifted in bypass permissions
mode. With settings `sandbox.mode` the kernel confines local commands too
(PRD-060): it is opt-in, set only by the user or the administrator, applies in
bypass mode, and fails closed — a sandbox that cannot be enforced stops the run
rather than being weakened. The Docker executor still confines the whole filesystem. Approval gates
are advisory only after the executor's hard checks.

**Consequences.** Autonomy stays high and dangerous actions remain bounded even
if the model ignores instructions.

## ADR-007: A Claude-Code-shaped TUI

**Context.** Operators already know Claude Code's terminal interface.

**Decision.** Mirror its layout precisely: logo block, `❯`, `●`, dim status and
cost lines, framed input, `⏵⏵ auto mode on` footer.

**Consequences.** Familiarity over originality. The spec lives in `docs/tui.md`
and the renderer is tested against it; changing the look requires updating the
spec.

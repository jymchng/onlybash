# Agent lifecycle, end to end

This document traces one task from submission to result, naming the code that
implements each step.

## 1. Definition

An agent is created once and reused:

```http
POST /v1/agents
{
  "name": "research-agent",
  "model": "claude-sonnet-5-5",
  "provider": "anthropic",
  "runtime": "freehand",
  "capabilities": ["bash", "delegation"],
  "execution": {"mode": "autonomous", "max_runtime": 3600, "max_budget": 5.0},
  "sandbox": {"executor": "docker", "network": true}
}
```

The definition sets identity and **boundaries**. It does not describe a
workflow. `internal/api/routes_agents.go` validates and stores it.

## 2. Submission

```http
POST /v1/agents/{agent_id}/tasks
{ "input": "Compare MCP and A2A for enterprise agent integration" }
```

* `internal/api/routes_tasks.go` creates a task in `CREATED`, transitions it to
  `ACCEPTED`, persists it and returns `202 {task_id, state:ACCEPTED}`.
* If `Idempotency-Key` is present and was seen before, the original task is
  returned unchanged.
* The handler calls the injected `TaskExecutor` (wired in
  `internal/server/server.go` → `Executor.Run`), which returns immediately.

## 3. Session

`internal/server/executor.go`:

1. Creates a `core.Session` for the agent with its own workspace path, budget
   snapshot and endpoint (`agent.session.<id>.inbox`).
2. Registers the session with the fabric registry under a lease.
3. Transitions the task to `RUNNING`.

An agent can have many sessions. The session, not the agent, owns resources.

## 4. Execution

`internal/runtime` runs the model loop:

1. Build a short system prompt: workspace, tools, context management, remaining
   budget, approval policy. No plan, no prescribed steps.
2. Run a model turn with the tools available.
3. For each tool call, execute it (`sandbox.Executor` for `bash`; workspace-safe
   file tools for read/write/edit; the transcript tool for memory; delegation for
   `task`).
4. Append results to `transcript.json`, emit events, record usage in the meter.
5. Checkpoint every few turns and after tool errors.
6. Repeat until the model stops calling tools, the budget ends, the task is
   cancelled, or an approval is denied.

## 5. Observation

* `GET /v1/tasks/{id}/events` replays the event log.
* `GET /v1/tasks/{id}/events/stream` streams new events over SSE.
* `GET /v1/sessions/{id}` shows the resource meter.
* `GET /v1/sessions/{id}/transcript` shows the model-editable working memory.
* `GET /v1/sessions/{id}/checkpoints` shows infrastructure-owned state.

## 6. Completion

The task ends in exactly one of `COMPLETED`, `FAILED` or `CANCELLED`.

* `COMPLETED` carries `result` (the model's final answer) and the task's
  `artifact_refs`.
* `FAILED` carries `error` (provider failure, budget exhaustion, sandbox error).
* `CANCELLED` is set when the operator cancels or the session is closed.

The session is unregistered from the fabric when the task finishes; its
workspace remains on disk for inspection.

## 7. Delegation

An agent may call the `task` tool to delegate a self-contained subtask to
another agent (`internal/runtime/tools_task.go`). The tool calls the injected
`runtime.Delegator`; the server-side implementation is
`internal/server/delegator.go`, installed per run by the executor
(`internal/server/executor.go`, `Executor.executeTracked`).

### Mechanics

0. **Options and announcements.** The tool's optional `description` and its
   `wait` flag travel to the delegator on the context
   (`runtime.WithDelegationOptions`), keeping the `Delegator` interface
   unchanged. The delegator labels the child task (`metadata.description`,
   `metadata.background`) and records `subagent.started` /
   `subagent.finished` on the **parent** task, which clients use to drive the
   agent panel (see `docs/api.md`).

1. **Resolution.** `Delegate(ctx, agentRef, input)` resolves `agentRef` as an
   agent id first, then as a unique name. If neither matches, a child agent is
   **spawned on the fly**: a clone of the parent agent with the same model,
   provider, capabilities and sandbox policy, labelled `delegated=true` and
   `parent=<agent id>`.
2. **Unlimited child execution.** The spawned child's execution config has no
   run limits (`MaxTokens`, `MaxTurns`, `MaxRuntimeSec` and `MaxBudgetUSD` all
   `0`, `Unlimited: true`); it keeps the parent's mode, per-tool output cap
   and approval policy. See "Limits" in
   [configuration.md](configuration.md) for all limits and bounds.
3. **Parent linkage.** A child task is created with `ParentTaskID` set to the
   parent task, transitioned `CREATED → ACCEPTED` through
   `TaskState.TransitionTo`, and a `task.accepted` event is recorded with
   `parent_task_id` and `delegated` flags for traceability.
4. **Execution.** The child runs synchronously through the same
   `executeTracked` path as a top-level task — same state machine, same event
   log — and its final output is returned to the parent as the tool result. If
   the child ends `FAILED`, `Delegate` returns an error carrying the child's
   error text rather than an empty success, so the parent's model sees the
   failure it can react to.
5. **Depth cap.** `maxDelegationDepth = 4` bounds recursive spawning. Depth is
   carried on the per-run `delegator` and is immutable, so the cap survives the
   goroutine boundary each child run crosses; a delegator already at the cap
   refuses with `delegation depth limit (4) exceeded` before resolving or
   spawning anything.
6. **Cancellation propagation.** The child runs in the parent's context, so a
   cancelled (or deadline-expired) parent cancels the child run too.
7. **No inheritance.** A child never inherits the parent's transcript,
   credentials or permissions: it gets a fresh session, its own workspace, its
   own `transcript.json` and its own scoped agent configuration. The only
   thing it carries from the parent is the task input string.

### Parallelism

Delegation is genuinely concurrent. The `task` tool fires each non-waiting call
(`wait: false`) from its own goroutine, and every run — parent or child — gets a
fresh `runtime.EngineImpl`. The engine's `runSerial` mutex is therefore per-run
and never shared across delegations, so N task calls issued in one turn execute
their children in parallel rather than queueing behind one another. The server
`Executor`'s `inflight` map is guarded by a short-lived mutex that is not held
during execution, so it does not serialize runs either.

Because children run in independent goroutines, the delegator holds no mutable
shared state apart from the immutable depth. A test drives five concurrent
`Delegate` calls against a provider that takes 400 ms per turn and asserts the
batch finishes well under the 2 s a serialized run would need.

## 8. Recovery

If the server dies mid-task:

1. The task stays `RUNNING` in the store.
2. `POST /v1/tasks/{id}/resume` loads the latest checkpoint.
3. The runtime replays the transcript, re-establishes the workspace and lets the
   model continue from where it was.

Restoring the process is not restoring the agent: the model reconstructs its
position from the saved context, artifacts and task state. That is why the
transcript is model-editable but the checkpoints are not.

### Engine-per-run (delegation requirement)

Each run gets its own `runtime.EngineImpl` (`internal/server/executor.go`,
`executeTracked`). A shared engine would deadlock: the parent's `engine.Run`
holds the engine's `runSerial` mutex for its entire lifetime, so a synchronous
child run inside the same engine would block until the parent's budget expired
(diagnosed by a SIGQUIT goroutine dump during live validation; see
`evidence/24-delegation-final-validation.md`). Run state is per-run
(`runState`), so separate engines cost one small allocation per task.

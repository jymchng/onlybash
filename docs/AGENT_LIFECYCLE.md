# Agent lifecycle, end to end

This document traces one task from submission to result, naming the code that
implements each step. The HTTP parts are those of a shared `onlybash server`; the
per-user daemon behind the terminal client serves the same API.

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
  returned unchanged. The task's id comes from the key, so the store takes it
  once, whatever became of an earlier answer (`internal/api/submit_once.go`).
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

1. Build the system prompt: environment, tools, care, context, remaining budget,
   permission mode ([prompts.md](prompts.md)). No plan, no prescribed steps.
2. Run a model turn with the tools available.
3. For each tool call, check the permission rules, the mode and the hooks, then
   execute it: `sandbox.Executor` for `bash`, which also does all file work, the
   `transcript` tool for memory, the delegator for `task`. Calls next to each other
   that only read run side by side.
4. Append results to `transcript.json`, emit events, record usage in the meter.
5. Checkpoint every five turns and after tool errors.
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
workspace remains on disk until the session is deleted.

## 7. Delegation

An agent may call the `task` tool to delegate a self-contained subtask to
another agent (`internal/runtime/tools_task.go`). The tool calls the injected
`runtime.Delegator`; the server-side implementation is
`internal/server/delegator.go`, installed per run by the executor
(`internal/server/executor.go`, `Executor.executeTracked`). What a person sees of
it, and agents described in files, is in [agents.md](agents.md).

### Mechanics

0. **Options and announcements.** The tool's optional `description` travels to the
   delegator on the context
   (`runtime.WithDelegationOptions`), keeping the `Delegator` interface
   unchanged. The delegator labels the child task (`metadata.description`,
   `metadata.background`) and records `subagent.started` /
   `subagent.finished` on the **parent** task, which clients use to drive the
   agent panel (see `docs/api.md`).

1. **Resolution.** `Delegate(ctx, agentRef, input)` resolves `agentRef` as an
   agent id first, then as the unique name of an agent a person created, then as an
   [agent file](agents.md). If none matches, a child agent is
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
4. **Execution.** The child runs through the same `executeTracked` path as a
   top-level task, with the same state machine and event log. The tool returns
   `{"status": "dispatched"}` at once; the answer, or the error of a child that
   failed, reaches the parent as a `<task-notification>` before its next model call,
   or starts a turn when the parent is idle. A child that started children of its own
   ends its turn when it has heard of all of them. A message of the parent to a child that
   has ended starts a turn of that child, whose answer goes the same way
   (`internal/server/comeback.go`).
5. **Depth cap.** Three levels (`ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH` sets another
   number) bound recursive spawning. Depth is
   carried on the per-run `delegator` and is immutable, so the cap survives the
   goroutine boundary each child run crosses; a delegator already at the cap
   refuses with `delegation depth limit (3) exceeded` before it starts anything.
   **At once.** The `task` tool takes a place for each subagent of a conversation, nested ones
   included, and refuses the call when all are taken: 64, or 32 with 4 GB of memory or less
   (`ONLYBASH_MAX_CONCURRENT_SUBAGENTS`). Agents of workflows and teammates take none.
6. **Cancellation.** A cancelled parent cancels its children. The exception is a
   person at the prompt who stops a turn: the subagents then go on.
7. **What a child gets.** A session and a `transcript.json` of its own, the task's
   text, and the parent's restrictions: permission mode, deny rules, `--tools`,
   sandbox. In a git project it works in a worktree of its own, else in the parent's
   folder. The worktrees of nested children are beside each other, not one in the other, and
   one goes when its last turn ended and nothing changed in it (`internal/server/agent_trees.go`). It does not see the parent's conversation; a `/subtask` starts with a copy.

### Parallelism

Subagents run at the same time. The `task` tool starts each call in its own
goroutine, and every run, parent or child, gets a fresh `runtime.EngineImpl`. The engine's `runSerial` mutex is therefore per-run
and never shared across delegations, so N task calls issued in one turn execute
their children in parallel rather than queueing behind one another. The server
`Executor`'s `inflight` map is guarded by a short-lived mutex that is not held
during execution, so it does not serialize runs either.

Because children run in independent goroutines, the delegator holds no mutable
shared state apart from the immutable depth. A test drives five concurrent
`Delegate` calls against a provider that takes 400 ms per turn and asserts the
batch finishes well under the 2 s a serialized run would need.

## 8. Recovery

The per-user daemon marks a task that ran when it died as `FAILED` and does not
start it again; the next prompt goes on from the saved conversation. On a server
with PostgreSQL:

1. The task stays `RUNNING` in the store until the dead server's lease on it ends.
2. `POST /v1/tasks/{id}/resume` loads the latest checkpoint.
3. The runtime replays the transcript and lets the model continue from there.

Restoring the process is not restoring the agent: the model reconstructs its
position from the saved context, artifacts and task state. That is why the
transcript is model-editable but the checkpoints are not.

### Engine-per-run (delegation requirement)

Each run gets its own `runtime.EngineImpl` (`internal/server/executor.go`,
`executeTracked`). A shared engine would hold a child back until its parent ends,
because `engine.Run` holds the engine's `runSerial` mutex for its whole life
(`evidence/24-delegation-final-validation.md`). Run state is per-run
(`runState`), so separate engines cost one small allocation per task.

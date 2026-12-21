# PRD-035: Agent record lifecycle

Status: proposed · Wave: 3 · Depends on: 032 (agent list filters) · Enables: —

## Problem

Every subagent, spawned session and CLI launch creates an agent record that
nothing ever deletes.

1. **Created per run.** `ensureAgent` creates a new agent on every
   `onlybash run`, `onlybash chat` and `onlybash task submit` that has no
   `--agent` (`cmd/onlybash/cli_helpers.go:220-244`, called from
   `cli_run.go:45`, `cli_chat.go:481`, `cli_task.go:82`). The subagent
   delegator creates one per child (`internal/server/delegator.go:257-274`),
   and the session spawner creates one per spawned session
   (`spawner.go:267-280`).
2. **Nothing deletes them.** The only removal is the manual
   `DELETE /v1/agents/{id}` (`internal/api/routes_agents.go:213`) or
   `onlybash agent delete` (`cmd/onlybash/cli_agent.go:206`).
   `PurgeSession` removes a session's tasks, events, artifacts, checkpoints,
   approvals and workflow runs but not its agent
   (`internal/store/memory.go:438`, `postgres.go:370`).
3. **It accumulates.** This development daemon's `state.json` holds **159
   agents for 14 sessions and 56 tasks**; 60 are named `onlybash-cli` (CLI and
   TUI launches, and spawned sessions, which use that name too:
   `spawner.go:269`) and the rest carry task-specific names (delegated
   subagents and hand-made agents). Nothing shrinks the list, and
   `onlybash agent list` prints all 159 rows.
4. **It costs on every read.** Agents are deep-copied on `ListAgents` and
   `GetAgent` (`memory.go:1122-1131`), serialised into every state snapshot
   (`memory_persist.go:172-175`), and looked up by the hub and the mention
   picker (`agents_hub.go:203`, `mention.go:203`).

The delegator already labels its children (`{"delegated":"true",
"parent":…}`, `delegator.go:267`), so there is a convention to extend rather
than invent.

## Goal

An agent record lives exactly as long as something references it (or as long
as a person keeps it):

1. CLI ephemeral agents are reused across invocations, not created per run;
2. an agent created for a session is deleted with that session when nothing
   else references it;
3. a reaper removes unreferenced auto-created agents older than a retention
   window;
4. hand-made agents are never touched, and auto-created ones can be hidden
   from listings.

## Non-goals

- Deleting agents that any session, task or approval references.
- Changing what an agent is or how sessions inherit its configuration
  (`docs/ARCHITECTURE.md` "Agent ≠ session").
- Purging sessions (that is an existing explicit operation).

## Design

### 1. Mark what was created automatically

`core.Agent.Labels` (`core/types.go:266`) gains, for every auto-created agent:

| Label | Value |
| --- | --- |
| `auto` | `"true"` |
| `auto_kind` | `"cli"` (ensureAgent), `"subagent"` (delegator), `"spawn"` (spawner) |
| `created_by` | the creating session id, when there is one |

The delegator keeps its existing `delegated`/`parent` labels for compatibility
and adds `auto=true`. Existing unlabeled agents are not assumed ephemeral:
they are only reaped if a person asks (`--include-unlabeled`).

### 2. Reuse CLI agents

`ensureAgent` first asks the store for an auto CLI agent matching the run's
provider, model and runtime (`GET /v1/agents?label=auto=true&label=auto_kind=cli`,
using 032's filters), and reuses the oldest match. It creates one only when
none exists. Concurrent launches may each create one; after creating, each
re-lists and reuses the oldest match, and deletes its own new record if
nothing references it yet. The result converges to one agent per
configuration without a lock, and no run ever fails because of the race.

### 3. Delete with the session that owns it

After `PurgeSession` (the store part of `DELETE /v1/sessions/{id}`; the
workspace cleanup in `docs/OPERATIONS.md:164-168` is separate), the server
deletes the agents whose `created_by` is one of the removed sessions **and**
that no remaining session, task or approval references:

```sql
SELECT DISTINCT agent_id FROM sessions WHERE agent_id = ANY($1)
UNION SELECT DISTINCT agent_id FROM tasks WHERE agent_id = ANY($1)
```

`tasks(agent_id)` is indexed (`postgres.go:66`); `sessions` has no
`agent_id` index today, so one is added. In `Memory`, `sessionsByAgent`
already exists (`memory.go:32`) and `tasks` are scanned once for the small
candidate set. The check and the delete run under the store's lock (Memory) or
in one transaction (Postgres), so a session created concurrently with the same
agent is not orphaned.

### 4. Reaper

On daemon start and every 24 h: delete auto agents with no referencing
session, task or approval and `created_at` older than `agentRetentionDays`
(default 7, `-1` disables, `0` deletes as soon as unreferenced). It is a
store method so both backends do the same thing, and it is logged with a
count. Hand-made agents (no `auto` label) are never candidates.

### 5. Listings

`GET /v1/agents?auto=false` filters auto agents (default unchanged: all).
`onlybash agent list` hides them by default and shows them with `--all`
(or `auto=true`); `--json` follows the same flag. The TUI mention picker and
hub pass `auto=false`: an ephemeral run agent is not something a person
chooses by name.

## Alternatives

- **Delete the agent when the task ends**: a session outlives its tasks and
  resume needs the agent's provider/model; deleting at task end would break
  `onlybash --resume`.
- **Keep one global ephemeral agent forever**: simplest reuse, but concurrent
  runs with different models would fight over it; matching by provider/model
  keeps one per configuration.
- **Reference counting in the agent record**: a counter can drift after a
  crash; querying the referencing tables is self-healing.

## Compatibility

- New labels only; the JSON shape is unchanged.
- `onlybash agent list` hides auto agents by default: documented in
  `docs/guides/questions-answered.md` and the CLI help; `--all` restores the
  full list.
- A reaper deleting old auto agents is a data deletion: it is off for
  unlabeled agents, bounded to 7 days by default, and listed in
  `docs/OPERATIONS.md`.
- Postgres needs the `sessions(agent_id)` index; idempotent DDL as usual.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S35-1 | Two `ensureAgent` calls with the same provider/model create one agent and return the same id | `cmd/onlybash/cli_test.go` with a fake server |
| S35-2 | 20 concurrent `ensureAgent` calls all return a usable id, never error, and exactly one auto CLI agent remains afterwards (losers reuse the oldest and delete their own unreferenced record) | same, `-race` |
| S35-3 | Purging a child session deletes its auto agent when unreferenced, keeps it when another session references it, and never deletes an unlabeled agent | `internal/store/memory_test.go`, `postgres_test.go` |
| S35-4 | The reaper deletes old unreferenced auto agents, keeps referenced ones, keeps unlabeled ones, honours `agentRetentionDays` | same |
| S35-5 | `agent list` hides auto agents; `--all` and `?auto=false` behave as documented | `cmd/onlybash/cli_test.go`, `internal/api/api_test.go` |
| S35-6 | A workflow with 10 subagent sessions ends with the same agent count as before it started, after their sessions are purged | `internal/server/delegator_test.go` |
| S35-7 | The Postgres reference check uses the new index and one transaction (query count) | `postgres_test.go` (skips without `ONLYBASH_DB_URL`) |

## Acceptance

- 100 sequential CLI launches create one CLI agent, not 100 (S35-1 extended
  to a loop).
- Purge returns the agent count to its pre-run value (S35-6).
- On the daemon state measured above, a dry-run reaper reports every agent
  that no session or task references and deletes none that is referenced;
  the report is recorded in `evidence/`.
- `go test -race ./internal/server ./internal/store ./cmd/onlybash` passes.

## Rollout

Labels and reuse first (no deletion), then the purge hook, then the reaper
(default on with the 7-day window), then the listing filter. Each is a commit
on one branch; `docs/OPERATIONS.md`, `docs/api.md` (`?auto=`) and the CLI help
are updated with them.

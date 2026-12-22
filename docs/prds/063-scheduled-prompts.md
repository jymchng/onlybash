# PRD-063: Scheduled prompts

Status: proposed · Wave: 3 · Depends on: 062 · Enables: —

Research: [Agnes Code](../../research/agnes-code/README.md) (§3.1, candidate 1),
[Claude Code features](../../research/claude-code-features/README.md) (§3.6,
candidate 5), [Qoder](../../research/qoder/README.md) (§3.9).

## Problem

1. **Nothing runs a prompt later.** There is no schedule command, route or
   record. A person who wants a nightly dependency check uses the system's
   cron with `onlybash -p`, which has no shared history, no missed-run rule
   and no guard against two runs at once.
2. **The daemon would exit first.** Idle exit counts requests and running tasks
   (`internal/server/server.go:264-269`, `cmd/onlybash/server.go:209`), so a
   timer inside the daemon would stop with it.
3. **An unattended run can wait forever.** `spawnHere`
   (`internal/server/spawner.go:103`) already starts a session with a folder,
   model and permission mode, but marks it interactive (`:146`). A question
   then polls with no time limit (`internal/server/executor.go:941`).

Qoder's study rejected this until unattended spending and approvals had been
studied. Those two rules are settled below.

## Goal

A person can create, see, pause and delete a schedule that starts a prompt at a
time or repeatedly, in a new session or an existing one. Every due time runs at
most once, and every run leaves a visible result.

## Non-goals

- **A tool for the agent.** Only people create schedules in this version.
- Starting the daemon after a reboot; cron expressions; named time zones.
- Waiting for approvals; webhooks; schedules on remote hosts.
- A default prompt or any advice about what to schedule.

## Design

### 1. The record

`internal/core/schedule.go`, id prefix `sch_`:

| Field | Meaning |
| --- | --- |
| `name`, `prompt` | Prompt at most 32 KiB |
| exactly one of `at`, `every_seconds`, `daily`, `weekly` | One instant; at least 60 s, counted from creation; `09:00`; `mon,wed 09:00` |
| `session_id` or `project_dir` | An existing session, or a new session in this folder per run |
| `model`, `effort`, `permission_mode`, `isolation` | New sessions only, checked as `spawnHere` checks them |
| `max_turns`, `max_runtime`, `max_budget` | Optional limits per run; 0 is unlimited, as elsewhere |
| `status`, `status_reason` | `active`, `paused`, `ended` |
| `next_at`, `expires_at`, `machine_id`, `version` | |
| `runs` | The newest 20: slot, times, session, task, outcome, reason |

- `daily` and `weekly` use the daemon machine's local time. The next slot comes
  from the calendar date: a repeated hour fires once, and a skipped hour fires
  at the time Go's `time.Date` gives.
- Repeating schedules expire after 30 days unless `--expires` names another date
  or `never`. The creation output always shows the expiry. A forgotten schedule
  is the main spending risk.
- At most 50 non-ended schedules per daemon.

`ScheduleStore` (create, get, list, delete, compare-and-swap update by
`version`) follows `WorkflowStore` (`internal/store/workflow.go:20`): memory, an
additive `schedules` array in the state file, and a Postgres table.

### 2. The scheduler

`internal/server/scheduler.go`: one goroutine with an injected clock, started
only where `spawnHere` is allowed (`localProjects`, `spawner.go:58-60`). It
sleeps until the next `next_at` (at most 30 s, so a suspended laptop recovers)
and handles only schedules whose `machine_id` is its own.

For a due schedule:

1. **Skip for now** if a handover is draining (`cmd/onlybash/server.go:149`), the
   schedule's previous run is still going, or the target session is busy
   (`sessionBusy`, `spawner.go:739`). The slot stays due.
2. **Claim.** One compare-and-swap appends a run in state `claimed`, with its
   session and task ids already chosen, and moves `next_at` to the first slot in
   the future. Then **save the state file at once**: autosave runs every 5 s
   (`server.go:115`), and a crash in that window would repeat the slot.
3. **Start.** New session: `spawnHere`, with `spawnHow` gaining optional ids.
   Existing session: `startMessageTurnMeta` (`internal/server/messenger.go:333`),
   which gains an optional task id and keeps that session's settings. 065, in the
   same wave, adds a per-session turn gate; whichever lands second uses it here.
4. **Record** the outcome when the task ends: `completed`, `failed`,
   `cancelled` or `interrupted`, with a short reason.

**Missed runs collapse to one.** Whatever was missed while the machine slept,
the daemon was down or a run was going becomes a single run; the run records
`missed: N`. A missed `at` also runs once.

**After a crash.** For each unfinished run at start-up:

| Evidence | Action |
| --- | --- |
| No task record and no events for the task id | Start it now, with the same ids |
| Events, or a task that did not finish | `interrupted`; never started again |

Events are checked as well as the record because 062's reproduction showed that
a kill can lose a task record whose commands ran. An existing session gets
062's notice at its next turn.

**Three failures in a row** (including runs that could not start) pause the
schedule with the last reason. A missing folder or a deleted session pauses it
at once.

### 3. Unattended rules

- The run is not interactive and has no approval queue: `InteractiveKey` is
  `"false"` and `NoApprovalQueueKey` is `"true"` (`executor.go:854`, `:868`), as
  in print mode. Whatever needs a person is refused with the reason, and the
  model carries on. These values are set for existing sessions too.
- It waits for its background agents (`await_background_agents`,
  `internal/runtime/loop.go:1509`), since nobody wakes it.
- The permission mode is the schedule's, else the settings' default. Settings
  that forbid a mode still apply (`internal/server/executor_mode.go`).
  `bypassPermissions` must be named explicitly.
- Shells left running are listed in the run's record.
- The prompt is sent as written. Only a late run gets a line above it: `This
  scheduled prompt was due 2026-12-22 09:00 and started 2026-12-22 13:40.`

### 4. Keeping the daemon up

`IdleFor` returns 0 while a schedule is active on this machine. Paused and ended
schedules do not count. `onlybash status` shows the number of active schedules
and the next due time. **After a reboot or `onlybash stop`, nothing runs until
OnlyBash is next used**; `schedule add` says so.

### 5. Surfaces

```text
onlybash schedule add (--at T | --every 2h | --daily 09:00 | --weekly "mon,wed 09:00")
    [--dir D | --session S] [--name N] [--model M] [--permission-mode P]
    [--isolation worktree] [--max-turns N] [--expires DATE|never] PROMPT
onlybash schedule list | show ID | pause ID | resume ID | run ID | rm ID
```

- `add` prints the resolved schedule, folder, mode, expiry and next three times,
  then asks for confirmation. It needs a terminal (see Security).
- `run` starts one now, without moving `next_at`. `resume` starts from the next
  future slot. `rm` keeps the sessions the schedule made.
- `/schedule` in the TUI lists schedules; `/schedule add …` takes the same
  arguments and shows the same card before saving.
- `GET|POST /v1/schedules`, `GET|DELETE /v1/schedules/{id}`, and `POST
  /v1/schedules/{id}/pause|resume|run`. Changes publish `schedule.changed`.

Runs are ordinary background sessions titled with the schedule's name, so the
agents hub, `logs`, `attach` and `/resume` work unchanged.

## Alternatives

- **System cron, launchd or Task Scheduler.** Three integrations, and still no
  history or overlap rule. It remains the answer for machines that reboot.
- **A session timer like `/loop`.** Dies with the client.
- **`ClaimIdempotency` per slot.** Its claim expires, and it would be a second
  record to keep consistent with the run. The schedule's own version is enough.
- **Run every missed slot.** A week offline would start a burst of stale work.
- **`dontAsk` as the unattended rule.** It would replace the chosen mode; the two
  metadata keys only remove the person.
- **Keep approvals pending with a time limit**, as Agnes does. Useful, but it
  needs notification and expiry work. Later.

## Compatibility

Nothing changes until a schedule exists. The state file gains an optional array;
an older binary ignores it and **drops it on its next save**, which the release
notes must say. Route and command inventories gain entries.

## Security

- **"Only people" is not a hard boundary.** An agent with `bash` runs as the same
  user and could call the CLI or the local API. Requiring a terminal for `add`
  stops the ordinary case; a determined command can get around it. Every
  creation is therefore logged and visible in `list`, `status` and the hub.
- Prompts are stored in the state file (mode 0600) like task input. Do not put
  secrets in them.
- A schedule cannot exceed what its creator can do by hand, and never answers a
  permission question.
- Spending is bounded by expiry, the failure pause, one run at a time and the
  optional limits. `max_budget` needs a known price for the model, so it is not
  the only guard offered.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S63-1 | Next slot for every kind, both daylight-saving changes, month and year ends | `internal/core/schedule_test.go` |
| S63-2 | Validation: two kinds, none, under 60 s, bad weekday, oversized prompt, the 51st | same |
| S63-3 | Store round trip and version conflict: memory, file, Postgres | `internal/store/schedule_test.go` |
| S63-4 | A due schedule starts one session with its folder, model and mode | `internal/server/scheduler_test.go` |
| S63-5 | Two schedulers on one store: one run per slot | same |
| S63-6 | Ten missed slots: one run, `missed: 10`; a missed `at` runs once | same |
| S63-7 | Crash after the claim, before the task: started once after restart | same |
| S63-8 | Crash with events but no task record: `interrupted`, not restarted | same |
| S63-9 | Previous run going, session busy, draining: deferred, then one run | same |
| S63-10 | A question and a permission request are refused; the run ends | same |
| S63-11 | Three failures pause it; so do a missing folder and a deleted session | same |
| S63-12 | `IdleFor` with active, paused and ended schedules | `internal/server/server_test.go` |
| S63-13 | Routes, and CLI `add` refused without a terminal | `internal/api/routes_schedules_test.go`, `cmd/onlybash/cli_schedule_test.go` |
| S63-14 | `/schedule add` saves nothing until confirmed | `internal/tui/schedule_cmd_test.go` |

## Acceptance

- S63-1 to S63-14 pass with `-race`, using the fake clock and no real waits.
- By hand: a one-minute schedule runs twice with no client open; `kill -9`
  during a run gives `interrupted` and the next slot still runs.
- The binary stays within budget (`scripts/binary-size.sh`); no new modules and
  no embedded time-zone data.

## Rollout

One PR: record and store, scheduler, routes and CLI, then `/schedule`. Document
in `docs/reference.md`, `docs/api.md` and `docs/OPERATIONS.md`, including the
reboot limit; update both inventory goldens.

**Later:** a service unit for reboots; approvals that wait and expire; cron
expressions and named zones; editing (for now, remove and add); an agent tool that always asks a person.

## Implementation notes

Shipped: `internal/core/schedule.go`, `internal/store/schedule.go`,
`internal/server/scheduler.go`, the routes, `onlybash schedule` and
`/schedule`. The last two share `internal/schedule`. Details and deviations:

- **The timer is a chain, not a goroutine**, and stops when no schedule is
  active and no run is under way.
- For an existing session, the idle check, the claim and the task's creation are
  one step under 065's turn gate. Prompts sent during the run wait for it.
- If the claim cannot be saved to disk, the run does not start and counts as a
  failure.
- **A run names the process that claimed it** (`owner`). Without that, a second
  scheduler on the same store could take a run in progress for a crashed one. A
  process adopts another's unfinished run only in its first tick.
- A run recorded as started is `interrupted` even when both its task and its
  events are lost; the PRD's table only covers a claimed one.
- Stopping the daemon marks its runs `interrupted`. That is not a failure and
  does not count towards the three.
- When the settings' default mode is `bypassPermissions` and the schedule names
  none, a new session runs in `auto`.
- `POST /v1/schedules?dry_run=true` produces the card shown before saving.
- `--effort`, `--max-runtime` and `--max-budget` exist too.
- The state file is replaced atomically but not synced, as before: a power
  failure just after a claim can lose the claim and repeat the slot.

Not verified: the Postgres store, which needs `ONLYBASH_TEST_DB_URL`.

Later: pausing, resuming and removing from the TUI, and a TUI row on
`schedule.changed`.

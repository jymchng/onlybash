# Operations

## Running

```sh
onlybash server --addr :8080          # API + runtime host
onlybash server --addr :8080 &        # background
```

Configuration comes from the settings files and the environment, which wins: see
[configuration.md](configuration.md), [env-vars.md](env-vars.md) and
[.env.example](../.env.example). The server logs structured JSON to stderr by default; set `ONLYBASH_LOG_FORMAT=text` for
human-readable logs and `ONLYBASH_LOG_LEVEL=debug` when diagnosing.

## Health

`GET /healthz` returns:

```json
{"status":"ok","version":"v0.3.0","components":{"store":"ok","fabric":"ok"}}
```

`status` becomes `degraded` when the store ping fails. Wire this into your
orchestrator's liveness probe. `GET /v1/runtime/info` reports the provider,
runtime and transport actually in use.

## What to watch

| Signal | Where | Meaning |
| --- | --- | --- |
| Task state distribution | `GET /v1/tasks?state=FAILED` | Rising failures usually mean provider errors or budget exhaustion. |
| Event volume | store events / SSE clients | A task spamming `tool.start` may be looping; budgets will stop it. |
| Session count | `GET /v1/sessions?alive=true` | Leaked sessions indicate crashed runtimes or missed heartbeats. |
| Approvals pending | `GET /v1/approvals?state=pending` | Stalled approvals block `WAITING_FOR_APPROVAL` tasks. |
| Spend | `GET /v1/sessions/{id}` `.resources.used_cost` | The meter is authoritative; budgets are enforced against it. |

## Common failure modes

**Task stuck in `RUNNING`.** The runtime process died (server restart, OOM).
Resume it: `POST /v1/tasks/{id}/resume`. The per-user daemon does not leave a task
like this: it marks it `FAILED` at its next start. On Postgres the server that runs a task
holds a lease on it, so this answers `409` while the task runs in any server.
The lease ends with the run, and with a clean stop. Only a crash leaves it: then
the answer is `409` for up to `ONLYBASH_LEASE_TTL` (30s); try again after that. The
transcript and workspace are under `$ONLYBASH_DATA_DIR/sessions/<session_id>/`.

**The daemon was killed during a turn** (`kill -9`, the OOM killer, a panic).
Nothing is run again. The per-user daemon that starts next puts what was on the
screen into the conversation, from the session's `events.jsonl`: the prompt, the
unfinished answer whole (a long one is kept in `answer-<task>.part` in the
session's folder while it is written) and a `<task-notification>` that lists the
tool calls whose results are gone. Whoever opens the conversation again sees them,
with `■ Interrupted`, and the model knows them. Each call either finished (with its
one-line summary) or is of unknown outcome. A command ends with the daemon, and so do
background commands and workflows: the open terminal and the next turn say which. Only what
left its process group (`setsid`) may go on. On Windows nothing does.
At most 10 calls are listed per run, unknown outcomes first. A turn that had ended
just before the daemon died counts as completed. `onlybash -p` prints the part of
the answer that came and ends with 1. After a panic, and on Postgres, only the calls
are told, at the start of the next turn. A graceful stop needs no notice: it records
the calls itself. Limits:

- The log is not fsynced. It survives a killed process; a power loss can drop
  its last lines, and with them a call.
- On Postgres a task that has not ended may be running in another server, so a
  crashed one is reported once it is cancelled (`POST /v1/tasks/{id}/cancel`)
  or resumed.
- A subagent's own calls are not listed; its parent's `task` call is.
- The `task` tool answers before its subagent is stored. If the daemon was
  killed in that moment, the next turn is told that the subagent never started.
  This looks at the crashed runs and the last one before them, and not at
  teammates.

**The daemon stopped while a subagent worked** (killed, or `onlybash restart`).
The subagent is not started again. The next turn of the conversation that sent it
is told so once, with its name, and with the session that still has its context: a
message there (`send_message`) has it go on. What it had changed stays. The same
holds for a teammate that was at work, and what it had claimed of the team's list
is free again; the team itself is over. Not covered: an agent of a workflow, whose
run has its own report, and one that worked on a later message to it. On Postgres
a killed server's subagents are not told of; those of one that stops cleanly are.
- If the log cannot be read, the daemon logs a warning and the turn runs
  without a notice.

**Task fails with `budget exceeded`.** The message says which limit, and how to go on. Check `max_budget`, `max_tokens`,
`max_runtime` and `max_turns` in the agent definition. Omitted or `0` limits
are unlimited; only explicitly configured limits or `ONLYBASH_MAX_TURNS`
cap a run. See "Limits" in `docs/configuration.md` for every limit and
safety bound.

**`no route to destination`.** The target session's lease expired or it never
registered. Check `GET /v1/fabric/sessions` and the target machine's heartbeat.

**SSE stream ends immediately.** The task was already terminal when the stream
opened; fetch `/result` instead.

**Docker executor errors at startup.** The server cannot reach the Docker
daemon. Either mount the socket, grant the server user access, or switch to
`ONLYBASH_EXECUTOR=local`.

## When the daemon crashes

- A panic in a turn, a tool call or a request ends only that one. The message
  names a log in `~/.onlybash/crashes/`.
- When the whole daemon dies (killed, out of memory, a fatal Go error), open
  clients start the next one and go on. A turn that was running fails with one
  sentence and the log's path. It is not started again: what it had done stays
  done, and the model is told about calls it does not remember.
- On Windows with a server processor that has AMX (Intel Xeon from 2023 on; many
  cloud machines), a mistake that touches memory it must not, such as a nil
  pointer, can end the whole daemon instead of one turn. The log then says
  `exception dispatched below goroutine stack bottom`. This is a fault in Go
  ([golang/go#81238](https://github.com/golang/go/issues/81238)), without a
  released fix so far. Clients go on as described above.
- A request that was cut off is not sent again, because it may have arrived.
- A daemon that you stopped (`onlybash stop`) stays stopped: open clients say
  so. `/restart-daemon` or `onlybash restart` starts it.
- Background commands end with the daemon, however it ended. With the next prompt
  the model is told which of them did not finish, so that it neither waits for
  one nor reports a result that never came.
- One daemon works in a home folder. It holds a lock on `daemon/running` as long
  as it lives. The next one waits until the last has saved everything, 15 seconds
  at most. If `daemon.lock` or `daemon/control.key` is deleted or damaged, the
  daemon writes it again within seconds.
- A daemon that is alive but does not answer (an overloaded computer, or it hangs)
  is waited for, 20 seconds at most, and no second one is started. The message then
  names its process. `onlybash restart` ends it; when it does not react to that
  either, `kill -9` does.
- A daemon that cannot start says why at once, with the path of `daemon.log`.
- A damaged `daemon/state.json`, or journal of it, is kept as `state.json.bad-TIME`
  and the start rebuilds the list ([how](#a-damaged-list-of-conversations)). It is only
  rebuilt when it can be read: without the permission, or with a disk error, the
  daemon does not start and nothing changes.
- `onlybash doctor` shows when the last daemon ended unexpectedly, and its log.
- Crash logs hold no text of a panic, because it could contain a prompt or a
  key. Nothing is sent anywhere.

## A damaged list of conversations

When `daemon/state.json` or its journal is damaged, the next start of the daemon
rebuilds the list from, in this order:

1. every record that is whole in the damaged file, and every readable line of its
   journal;
2. `state.json.last`, the last good copy. It is made at a start and a stop, once an hour, and
   whenever a conversation was deleted, so that it holds nothing you deleted. It
   is a second name of the file: it costs no writing, and at most the room of one
   more `state.json`. A conversation whose folder is gone does not come back;
3. the folders in `~/.onlybash/sessions`: turns, dates, model and answers, and the
   project. Folders of older versions name the project only if files were changed
   in it; `--resume` shows the others under all folders. Names that you gave,
   and whether a conversation was archived, pinned or in the background, are in the
   first two places only.

What may not be the newest state takes the careful value: a conversation comes back
in the permission mode `manual`, unless it was in `plan` or `dontAsk`; schedules and
workflow runs come back paused. Resume them once you have looked at them. The next
`onlybash` says once what came back, and `daemon/rebuilt.json` keeps it.
`onlybash doctor` lists the damaged files that are kept; they can hold what you
deleted since, so delete them when you miss nothing.

`onlybash daemon new-state` still puts a damaged file aside for an empty list, if
the rebuilding itself fails.

A list that a version before this one had emptied comes back the same way:
`onlybash stop`, copy `daemon/state.json.bad-TIME` over `daemon/state.json`, start
`onlybash`. What was said since comes from the folders.

## What it does right now

`onlybash status` ends with a list of what OnlyBash does and what it waits for, in all
projects:

```text
now:
  waits for you fix the tests · since 12m · onlybash attach ses_… · allow bash? make release
  works         docs review · for 4m · 2 agents · check every page
  goal-max      add the limiter · goes on by itself at 14:32 · provider away · No connection to …
  command       web app · for 3h12m · npm run dev
  schedule      nightly report · next 2026-12-30 09:00
```

The rows are: questions that wait for you, running turns with their agents, goal-max runs,
`/goal` conditions, background commands and workflow scripts, and schedules. What is paused
stands there with the command that goes on with it. In the TUI, `←` shows the conversations and
`/tasks` what belongs to the open one.

## Scheduled prompts

`onlybash schedule` (PRD-063) runs inside the per-user daemon. An active
schedule keeps the daemon from exiting when idle; `onlybash status` shows how
many there are and when the next is due.

- **After a reboot or `onlybash stop`, nothing runs until OnlyBash is next
  used.** What was missed then becomes one run, which says how late it is.
- A run cut off by a crash or a stop is `interrupted` and is not started again;
  the next slot runs as usual. `onlybash schedule show ID` lists the runs.
- Times are the daemon machine's local time. When the computer goes to another time
  zone, or its clock is set back, the next times move with it within half a minute; a
  time at which a schedule ran already does not count twice. Where `TZ` names a place
  (`Europe/Berlin`), that place counts until the daemon starts again (`onlybash restart`).
- A prompt for one time (`--at`) whose provider is away when it is due waits and is sent
  again: after 15 minutes, then after as long as it has waited so far, at most four hours,
  for a day. Once its model has started a tool it is not sent again, so nothing runs twice.
- They go on when the computer gets another name. With `ONLYBASH_DB_URL` they belong to
  the name of the machine (`ONLYBASH_MACHINE_ID`), as other machines may share the database.
- An older OnlyBash binary does not know schedules and drops them from
  `state.json` when it next saves.

## Remote hosts over SSH

For a host in `remoteHosts` with `ssh` (PRD-013), the per-user daemon owns
these processes:

- One `ssh -N -L ~/.onlybash/ssh/<host>.sock:127.0.0.1:<port>` tunnel per
  host in use.
- A shared `ssh` master per host (`ControlPersist=10m`, socket in
  `~/.onlybash/ssh/` or `$TMPDIR/ob-ssh-<uid>/` when that path is too long).

What happens when:

- **Idle:** a tunnel closes (and its master with it) once the host has no
  mirrored session and has gone unused for `ONLYBASH_REMOTE_IDLE_MS`
  (default 15 min). The daemon log says `closed idle SSH tunnel`.
- **Daemon stops:** it ends every tunnel and master.
- **Tunnel drops:** the next handshake sets everything up again. That
  includes a remote daemon that exited when idle (`daemon ensure` restarts
  it, and its new key is read).
- **Something fails:** `onlybash remote test <host>` prints each step (ssh,
  onlybash, daemon, key, tunnel, handshake) with the failing command's
  stderr. Common causes:
  - `ssh … failed: Permission denied (publickey)`: the host needs a key in
    your agent or `IdentityFile`. OnlyBash never prompts.
  - "too old": install onlybash there, or set `install: true`.
  - "not a loopback port": the remote daemon was started with a public
    `--addr`.

The remote daemon's control key never touches this machine's disk, logs or
transcripts.

## Cluster fabric keys

The fabric consumers (PRD-014) verify every envelope against
`ONLYBASH_FABRIC_KEYS`, which every server of the cluster must share. To
deploy keys:

- Generate a key with `openssl rand -base64 32`. Store it with your other
  secrets (a secret store or a `0600` env file) and set
  `ONLYBASH_FABRIC_KEYS=k1=<key>` on every server.
- On NATS, a server without keys does not consume its inboxes. Its log says
  `fabric inbox consumers are off: set ONLYBASH_FABRIC_KEYS`.
- Refused envelopes are logged as `fabric: refused envelope` with the
  reason: not signed, signature does not verify, or an unknown source
  machine. They are not answered.

To rotate a key:

1. Set `ONLYBASH_FABRIC_KEYS=k2=<new>,k1=<old>` on every server and
   restart. The servers sign with `k2` and still accept `k1`.
2. Once the old envelopes are gone (JetStream keeps them at most 24 h; in
   practice, once no consumer is behind), set `k2=<new>` alone and restart
   again.

A server accepts sessions from other machines only with settings
`fabric.acceptSpawn: true` or `ONLYBASH_FABRIC_ACCEPT_SPAWN=1`.

## Workflow runs (goal-max)

Runs are stored with the daemon's other state: in the state file, or in
the `workflow_runs` table on Postgres. Each run is claimed by one daemon
(`owner`, a 30 s lease renewed every 10 s).

- **Clean stop.** `onlybash stop`, an update or an idle exit pauses running
  runs (`pause_reason: daemon_stopped`). The next start resumes them and
  counts no attempt for the interruption.
- **Crash.** The next daemon (or another server on the same database) takes
  over a running run once its lease has lapsed. The interrupted phase task
  counts as an attempt.
- **Provider away.** When the provider fails, cannot be reached or limits the rate,
  the run pauses (`provider_away`, `rate_limited`) without counting an attempt and goes on
  by itself: when the limit ends, if the provider says so, else after 1, 2, 4, 8, 16 and then
  every 30 minutes, for about a day. The terminal, `onlybash goal-max list` and `resume_at`
  say when; a message or `/goal-max resume` goes on at once, `/goal-max pause` ends the wait. The daemon stays for it, and after a
  restart it still holds. With `onlybash -p` the run stays paused instead.
- **Refused.** A key that is refused, no credit, or a model that is not there pauses it
  (`provider_refused`) until you resume it; what the provider said stands beside it.
- **A question that waits** when the daemon stops is asked again after the start.
- **Decode failure.** A run whose stored context does not decode is marked
  `failed` with the decode error. It is never repaired or restarted at
  clarify.

## Backup and restore

Everything durable lives in the store and `$ONLYBASH_DATA_DIR`:

* `agents`, `tasks`, `sessions`, `artifacts`, `checkpoints`, `approvals` —
  PostgreSQL when `ONLYBASH_DB_URL` is set. Else the per-user daemon keeps them in
  `~/.onlybash/daemon/state.json` (and `state.json.journal`, see below), and `onlybash server` only in memory (lost on restart).
* `events` — PostgreSQL with `ONLYBASH_DB_URL`; in the per-user daemon each
  session's events are its own append-only file,
  `$ONLYBASH_DATA_DIR/sessions/<id>/events.jsonl` (PRD-029), so a session and
  its history restore together.
* `$ONLYBASH_DATA_DIR/sessions/<id>/{workspace,memory,artifact}` — transcripts and
  file artifacts.
* `$ONLYBASH_DATA_DIR/snapshots/<id>.git` — file snapshots for `/rewind`
  (PRD-059), one per project, mode 0700; `sessions/<id>/snapshots.json` lists a
  session's. They hold copies of project files. Deleting the folder only takes
  away the ability to restore files.

**The state file and its journal.** While `state.json` is small it is written whole
at each save. From 1 MiB on, a save adds only the records that changed to
`state.json.journal`, one line for each save, so that its cost does not grow with
the conversations there ever were. The file is written whole again when the
journal is as long as the file, when a conversation is deleted, and when the
daemon stops; then the journal is gone. Copy both files, or stop the daemon first.

- From that size on the prompts and answers of finished turns are only in these two files.
  The daemon reads them there when somebody opens the conversation, and keeps up to 16 MB of
  those used last in memory. A file that somebody deletes while the daemon runs is written
  again, with all of it, at the next whole save.
- `state.json` begins with `"version":2` while there may be a journal, and with
  `"version":1` when it holds everything, as after a stop. A version of OnlyBash
  that knows no journal does not start with a file marked 2: from v0.8.165 on it
  says that a newer one wrote it, and changes nothing. Versions before v0.8.165
  keep it as `state.json.bad-TIME` and start with an empty list.
- After a crash or a kill the journal stays, and the next start reads both. To go
  back to an older version then, start this one and stop it (`onlybash stop`)
  first. `onlybash update` does the same by itself before it installs, or says why
  it cannot and installs nothing.
- The last line of a journal, cut off by a kill, counts as not saved. Any other
  line that cannot be read, the first too, is treated like a damaged state file.
- The journal names the state file that it belongs to. One that belongs to
  another is kept as `state.json.journal.other-TIME`; `daemon.log` and
  `onlybash doctor` say so.

Back up both together. A restore is consistent only if the database snapshot and
the data directory come from the same point in time.

**Event retention.** In the per-user daemon, stream frames (`model.delta`,
`model.restart`) are kept only as a 64 KiB tail per task in each session log;
record events are kept. Of live command output (`tool.output`) only the newest
event of a running call is kept, outside that tail, and none in the log once
the call ended; PostgreSQL keeps the last one of each task's 8 last finished
calls. When calls run side by side, a session log can keep one older line for
each other event stored in between, until the log is next compacted. Logs and
rows written before this rule are not cleaned up. A reader asking below the retained window gets one
`events.gap` event with `requested_after` and `oldest_seq`. Purging a session
removes its log. There is no setting yet; the bound is `store.DefaultDeltaBytes`.

## Schema upgrades

`OpenPostgres` applies the schema idempotently: it creates missing tables,
columns and indexes, including the generated `sessions.workspace` and
`tasks.project_dir` columns and their `text_pattern_ops` indexes that the
`project_dir` list filters use (PRD-032).

Adding a stored generated column rewrites the table once, and `CREATE INDEX`
holds a lock while it builds. On a large database, do both in a maintenance
window, creating the indexes concurrently beforehand (the schema then finds
them and skips them):

```sql
CREATE INDEX CONCURRENTLY IF NOT EXISTS sessions_workspace_idx ON sessions (workspace text_pattern_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS sessions_agent_idx ON sessions (agent_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS tasks_project_dir_idx ON tasks (project_dir text_pattern_ops);
```

**Events on the way to a client.** The server that runs a task hands the events
it has stored to the clients of that task itself; PostgreSQL is not asked for
them. For a task that another server on the same database runs, and for one that
no server runs yet, it looks into the database after 250 ms and then less often,
at most a second apart, so there an event can arrive a second later.

**Event sequence migration (PRD-030).** On Postgres, `(task_id, seq)` is now
unique. The first start of a new server against an existing database runs a
one-time migration inside a transaction: it deletes historical duplicate
`(task_id, seq)` rows, keeping the lowest `event_id` of each pair, logs
`store: removed duplicate event sequences` with the count, then creates the
unique index `events_task_seq_uniq`. Duplicates could only come from two
appenders racing for the same sequence, and one of each pair was already
unreachable through `after_seq`, so no event a reader could see is lost. The
migration locks the `events` table briefly (concurrent event writes wait), is
idempotent, and needs no manual step; back the database up first if you want to
inspect the removed rows. A duplicate insert after it fails instead of being
lost silently.

## Performance budgets

`go test ./...` (and CI's `go test -race ./...`) runs `TestPerformanceBudget*`
tests that guard the performance work of `docs/prds/001`–`007` and `031`.
They count work (allocations, bytes, entries looked at) and measure no time, so
a slow or busy machine does not fail them. `-short` skips them.

| Budget | Bound | Measured (evidence/163) | Guards |
| --- | --- | --- | --- |
| TUI `View`, 1,000 blocks, plain and styled | ≤ 150 / 300 allocs/op; ≤ 1.5 times the allocations and bytes of 50 blocks, and nothing above the screen laid out again | 55 / 113 allocs, ~0.1–0.2 ms | PRD-001 render cache |
| `store.ListEvents`, 100k events, window 10 | ≤ 3 times the allocations of copying the window; no other event looked at but by the binary search | ~7–16 µs | PRD-003 indexes |
| `Memory.Save`, 10k events, one new | ≤ 80 allocs/op | 34–40 allocs, ~30 ms | PRD-003 cached encoding |
| `Transcript.Size`, 1,000 entries | 0 allocs/op, no entry looked at | ~60 ns | PRD-004 |
| `Transcript.Prune`, 1,000 entries to half | 0 allocs/op, no kept entry looked at or moved | ~20 µs | PRD-004 |
| `Transcript.SaveAsync` burst, 1,000 entries, 100 calls | ≤ 1 MB/op, ≤ 2 file writes | ~707 KB, 2 writes | PRD-031 save coalescing |
| SSE delivery of an appended event | pushed: arrives with every timer at one hour | push, ms | PRD-002 |
| Between Enter and the request, project unchanged, no nested instruction files | 0 folders read, 0 Git processes (`TestTheIndexDoesNotListTheProjectAgain`) | 0, 0; one `git ls-files` over the whole project until card #499 | the wait after Enter in a large project |
| Git processes that keep a turn's snapshots | 2: one before, one after | 2 (3 until card #357) | start of a turn |
| Best of five starts: `version`, `-p` with a stand-in model, the terminal's first key | 2 s, 6 s, 6 s (`TestStartupCeiling`, `TestTerminalStartCeiling`, e2e) | see below | a start that waits for something |
| Binary size, linux/amd64 | ≤ 50,000,000 B, against accidents only | 30,757,026 B (v0.8.198) | PRD-036, PRD-081 |

**Start-up** (card #471: linux/amd64, 20 runs each, a shared machine with a load
of 3 to 9; the times vary by a factor of two and more, so read them as a size):

| From the start of the process to | Median | Worst |
| --- | --- | --- |
| the end of `onlybash version` | 88 ms (4 ms of processor time) | 204 ms |
| the first frame of the TUI, daemon running / not | 192 / 288 ms | 412 / 584 ms |
| the first key it takes, daemon running / not | 300 / 388 ms | 496 / 696 ms |
| the first frame of a resumed conversation of 2,000 entries, daemon running / not | 308 / 294 ms | 684 / 784 ms |
| the end of `-p hi`, stand-in model, daemon running / not | 510 / 663 ms | 996 / 1,084 ms |

With ten MCP servers, one of which never answers, the terminal starts as fast, and the first
answer comes after 5 seconds (32 before card #471); `-p` waits as long as `MCP_TIMEOUT` allows.
`evidence/card-471/start` has the program that measures it, and before and after.

A daemon takes the checksum of its own program, which grows with the program's size, after it
answers. What takes the time: starting the daemon, and with `-p` in a git project the 13 git
processes of a turn, most of them for `/rewind`. Reading the settings, which happens
several times in a start, takes about 0.1 ms each. The files are read each time; what the
same bytes mean is worked out once, for the sake of many turns at once (card #481).
A client looks for the daemon it started every 5 ms (100 ms until card #357). From
the daemon's being ready to the end of `onlybash session list` took 100 ms
before and 52 ms after (medians of 30 alternating pairs, faster in 25).

**Many conversations at once** (card #481: a stand-in model whose answers take 2 seconds in 40
pieces, a client that watches each conversation, 4 clients that read the API all the time,
`GOMAXPROCS=2`). The machine was shared, with a load of 15 to 22 on 4 processors, so read the
times as a size; processor time and allocations depend on it much less.

| Store, conversations at once | Turns a second | Added to a turn, p50 / p95 | Event at a client, p50 / p95 / p99 | Processor time, allocations per turn |
| --- | --- | --- | --- | --- |
| state file, 1 | 0.5 | 87 / 108 ms | 1 / 20 / 92 ms | 20 ms, 9,000 |
| state file, 50 | 13 | 0.8 / 2.4 s | 20 / 200 / 506 ms | 7.4 ms, 9,200 |
| state file, 1,000 that start together | 21 to 29 | 29 to 36 / 31 to 42 s | 0.7 to 1.9 / 5 to 8 / 6 to 10 s | 6.6 ms, 9,100 |
| PostgreSQL 16 on the same machine, 100 | 5.3 | 13 / 26 s | 0.2 to 0.3 / 0.7 / 1.3 to 2.2 s | 14 ms, 15,100 |

A turn that runs holds about 300 kB and two or three files; the daemon with 1,000 of them peaked
at 450 MB and 2,300 files. Afterwards the control sockets of the newest conversations stay open
(780 to 950 files in all, which does not grow any more). When 1,000 conversations start in the same moment
the wait is for the processor: their turns queue, nothing fails.

A daemon that has carried out 2,000 ordinary turns, however long ago, has under 90 MB, and one that
starts after them 71 MB. After 20,000 turns it is 100 to 250 MB, the most while it writes the state
file whole, and 440 MB for a moment at its start (card #530, `evidence/card-530-daemon-memory`). About 2.5 kB stay
in memory for each turn until its conversation is deleted; the prompts and answers do not. CI
fails when 2,000 turns take the daemon, or the next one's start, above 150 MB.

A daemon that has carried out 2,000 ordinary turns, however long ago, has 70 to 110 MB, and one that
starts after them about 70 MB. After 20,000 turns it is 100 to 250 MB, the most while it writes the state
file whole, and 440 MB for a moment at its start (card #530, `evidence/card-530-daemon-memory`). About 2.5 kB stay
in memory for each turn until its conversation is deleted; the prompts and answers do not. CI
fails when 2,000 turns take the daemon, or the next one's start, above 150 MB.

The API of an otherwise idle daemon with 1,000 conversations of 100 events each, requests a second
and p50 / p95 / p99 in ms (`test/load`, the same machine; an empty `net/http` server reached 3,100 /
3,900 / 6,400 there):

| Request | 1 client | 100 clients | 1,000 clients |
| --- | --- | --- | --- |
| one conversation | 1,003, 0 / 0 / 20 | 2,452, 7 / 195 / 208 | 2,495, 204 / 803 / 894 |
| the list of conversations | 447, 0 / 1 / 88 | 641, 105 / 412 / 500 | 467, 2,380 / 3,080 / 3,100 |
| the events of a turn | 293, 0 / 0 / 92 | 393, 211 / 608 / 701 | 302, 2,228 / 2,892 / 2,912 |
| a mix, with new conversations and prompts | 498, 0 / 0 / 92 | 516, 204 / 384 / 928 | 795, 997 / 1,896 / 2,014 |

One conversation with 60 subagents that write all the time does not hold up others: p95 of what
is added to the turns of 8 other conversations was 0.86 s without and 0.40 s beside them (state file), 2.0 s and 1.6 s
(PostgreSQL; 2.5 s and 7.3 s before card #481). CI runs both tests with generous limits
(`test/load/turns`, `.github/workflows/ci.yml`): 20,000 allocations and 400 kB written per turn,
10 s added to a turn with 100 at once, 3 s more beside 60 subagents. On that runner, where nothing
else ran, 100 conversations at once had 43 turns a second with 198 / 309 ms added (p50 / p95),
events at the clients after 6 / 13 / 51 ms, and 13,200 allocations for a turn; beside 60 subagents
p95 of what is added went from 46 to 49 ms.
`evidence/card-481-load` has all runs, before and after.

`scripts/binary-size.sh` builds the canonical release shape, reports the size,
sections and per-module attribution, checks reproducibility, and enforces the
size budget in CI (`--check`); `--timing` probes startup. See PRD-036.

Benchmarks (`go test -run '^$' -bench . -benchmem ./internal/...`) report
the same workloads; CI runs a one-iteration benchmark smoke that never fails
on timing. Before/after numbers: `evidence/158` (baseline) and `evidence/163`.

## Cleanup

Conversations and their files stay until somebody deletes them. With the
setting `cleanupPeriodDays`, a server and the per-user daemon delete those not
used for that many days, as `DELETE /v1/sessions/{id}` does, two minutes after
the start and every 24 h, one at a time. `onlybash cleanup --dry-run` or
`GET /v1/cleanup` lists them. What is in use or unclear stays; see
[Deleting old conversations](configuration.md#deleting-old-conversations). The
log line is `cleanup conversations=N prompts=N kept=N`. The file
`$ONLYBASH_DATA_DIR/cleanup.json` holds what was seen of the clock; without it,
nothing is deleted for a day. `onlybash purge PATH` deletes what is kept about one
project, whatever its age; its log line is `purge deleted=N left=N`.

**Agent records.** `onlybash run`, `chat`, `task submit`, the subagent
delegator and `spawn_session` label the agents they create (`auto=true`,
`auto_kind=cli|subagent|spawn`, and `created_by` for the session-scoped
ones). They are deleted again:

* Deleting a session (`DELETE /v1/sessions/{id}`, the second `ctrl+x` in the agents hub)
  also deletes the auto-created agents that session owned when no remaining session, task or
  approval references them.
* A reaper runs when a server or the per-user daemon starts and every 24 h. It
  deletes unreferenced auto agents older than `agentRetentionDays` (settings,
  default 7; `-1` keeps them forever, `0` deletes as soon as one is
  unreferenced) and logs how many it deleted. Hand-made agents, and agents a
  session or task still references, are never deleted.
* `onlybash agent list` hides auto agents; `onlybash agent list --all` shows
  them. `GET /v1/agents?auto=false` does the same for API clients.

With a large database the reaper's reference check uses
`sessions_agent_idx`; create it concurrently in a maintenance window as
described under "Schema upgrades".

## What is on the disk, and what limits it

`onlybash doctor` says under "Disk" what takes how much room in `~/.onlybash`.
A daemon removes leftovers two minutes after its start and once a day. It never
follows a link, and leaves alone what a person or an agent made.

| What | Limited by | After a kill in the middle |
| --- | --- | --- |
| `sessions/ID/`: transcript, events, images, tool output, workspace | nothing, until you delete the conversation or `cleanupPeriodDays` does | half-written files (`.NAME-N.tmp`) go after a day |
| `sessions/ID/events.jsonl` | the text that streamed is kept up to 64 KiB for each turn | a line that was cut short is left out |
| `tasks/ID/`: the list an agent team shares | goes with its conversation | |
| `daemon/state.json` and its journal | the conversations there are; the journal goes into the file when it is large | see [the state file](#backup-and-restore); half-written copies go after a day |
| `daemon/state.json.bad-*`, `.journal.other-*` | nothing: they are kept for you after damage only | |
| `daemon/spending.jsonl` | one line for each day, project, model and conversation; written anew when it has more than twice as many | the old file stays |
| `snapshots/` | 1 GB a project, 5 GB in all; the oldest go first | the next round goes on |
| `daemon.log` | 10 MB, and as much in `daemon.log.1`; looked at once an hour | the text is in both |
| `crashes/` | the newest 20 | |
| `own-commands/`: a `!` command that runs | 64 MB of output for each; goes with its end | what a crash left goes at the next `!` command, after an hour |
| `debug/` (`--debug`) | logs older than 30 days go, but never the newest 20 | |
| `history.jsonl` | its size; the oldest prompts go | half-written copies go after a day |
| `pasted/` | a day | |
| `received/` | 30 days | [files from other computers](configuration.md#pictures-and-files-for-a-conversation-on-a-host); 2000 files and 1 GB in all |
| `plugins/` | the installed version of each and the one before | a download goes after ten minutes, a copy that waited for your answer after a day |
| `bundles/`: what another host sent for a session here | a day; it is cloned at once | |
| `workspaces/`: those clones | nothing: an agent's work is in them. `doctor` names their size | |
| Worktrees of subagents (`.onlybash/worktrees` in the project) | removed when the subagent ends without changes, else kept for you | the next daemon does the same for those that were cut short |
| Control sockets | removed when the session closes | those that nobody answers go after an hour |
| The system's temporary folder | OnlyBash's own folders there (`onlybash-workflow-N`, `onlybash-bundle-N`, `onlybash-doctor-N`, `ob-probe-N`) end with their work | go after 7 days |
| `onlybash-copy-*`, `onlybash-memory-*` and prompts in the temporary folder | the system: they have your text, so OnlyBash does not delete what an editor or `/copy` left | |

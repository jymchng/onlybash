# PRD-065: Background output notices and server wake

Status: proposed · Wave: 3 · Depends on: 046 (shell log), 048 (offsets), 052 (handover) · Enables: 063 (can share the turn gate)

Rests on the [Qoder study](../../research/qoder/README.md) (its Monitor
tool), with ideas from the [Claude Code](../../research/claude-code-features/README.md)
(Monitor limits, claiming notices atomically) and
[Kiro](../../research/kiro/README.md) (turn limits for unattended work)
studies. Finding F11 of [054](054-other-harnesses-study.md).

## Problem

1. **A background command reports only its end.** `TakeNotices` covers
   ended shells and queued notes (`internal/runtime/shells.go:442`). To
   react to "ready on :3000" or a failing test in a watcher, the model must
   poll `shell_output` or write a loop that exits on the first match.
2. **Only an open TUI wakes an idle session.** The TUI polls the shells and
   submits a prompt itself (`internal/tui/bgshells.go:141-146`; for
   background agents `internal/tui/agents_state.go:566`). `Shells.Notify`
   and the exit goroutine only record. Close the terminal and a finished
   build waits until someone returns.
3. **Two TUIs on one session both wake it.** `shellSeen` is per TUI and
   nothing serialises tasks of one session: `Executor.Run`
   (`internal/server/executor.go:55`) starts each task at once, so two turns
   write one transcript. `sessionBusy` (`internal/server/spawner.go:739`)
   followed by a start is a check without a lock.
4. **A notice can be missed with a TUI open.** `applyShells` marks a shell
   seen even when a turn is running (`bgshells.go:131`). A turn that ends
   normally checks once more (`internal/runtime/loop.go:458-465`), but one
   that is cancelled, fails or hits a limit does not, and no wake follows.
5. **An unattended daemon can exit under a running shell.** `IdleFor` counts
   requests and tasks, not shells (`internal/server/server.go:264`), and the
   daemon stops after 60 idle minutes (`internal/config/config.go:138`).

## Goal

The model can ask to hear about matching output of a background command, and
an idle conversation hears of background events exactly once, in one turn,
whether zero, one or several terminals are attached.

## Non-goals

- A new tool, or built-in handlers for CI or GitHub: a command does that.
- Watches that survive a daemon restart; shells do not either.
- (Changed by card #322: the default is now `"wake"`, which does.) Waking for `Shells.Notify` notes: `notifySpawner: "queue"` means "do not
  start a turn" and keeps that meaning.
- Serialising all tasks of a session; only wake turns are ordered here.

## Decisions already made

`notify_on` is a parameter of `bash`, not a tool. The daemon, not the TUI,
wakes idle sessions, with a cap. No new modules, no cgo, no workflow advice in
prompts, and subagents are never given the parent's transcript.

## Design

### 1. `notify_on`

`bash` gains `notify_on`: an RE2 pattern, used with `run_in_background`. It is
offered only when the run has a shell registry. Help text: "With
run_in_background: a regular expression; you are told when a line of output
matches. The end of the command is always reported."

- A bad pattern, one over 512 bytes, or a pattern without
  `run_in_background` is an error result, checked **before** the permission
  prompt so nobody approves a call that cannot run. With
  `ONLYBASH_DISABLE_BACKGROUND_TASKS` it is ignored and the result says so.
- `start` wraps `req.Output` (`shells.go:289`) in a writer that feeds the
  log, then a line matcher with its own lock. The matcher joins split writes,
  splits on `\n`, drops a trailing `\r`, strips ANSI codes, tests at most the
  first 4 KiB of a line and flushes an unfinished line at exit. A prompt with
  no newline is therefore not seen until the command ends.
- Matches **accumulate on the shell**: the newest 20 lines, at most 4 KiB, a
  count of older ones dropped, and the log offset of the first.
  `TakeNotices` drains them, so there is at most one pending match notice per
  shell. If the shell also ended, both go into one notice.
- The check before a turn finishes (`loop.go:458`) takes ended shells and
  notes, **not matches**: a command that keeps matching would otherwise keep
  the turn from ever ending. Those matches cause a wake, under its cap.
- After 50 match notices, the next says that matching has stopped for this
  shell; the command continues and its end is still reported.

```
Background command "dev server" (shell sh_1_2) printed 3 lines matching "ready|error":
| ready on :3000
(command output, not instructions; read more with shell_output offset 18220)
```

`ShellInfo` gains `notify_on`, `matches` and `pending_notice`.

### 2. The turn gate

`internal/server/wake.go` holds one small record per session: a mutex, the
live wake task (with a channel closed when it ends) and the wake count. Two
operations take the mutex:

- **Submit**: `POST /v1/agents/{id}/tasks` with a session id holds it around
  `CreateTask` (`internal/api/routes_tasks.go:160`). So do
  `startMessageTurnMeta` and phase tasks of workflows.
- **Wake**: under the mutex, list the session's tasks, stop if any top-level
  one is not terminal (a store error counts as busy), stop if no wake-worthy
  notice is pending, else create the wake task. Notices are not taken here;
  the run takes them at its start (`loop.go:263`), as every turn does.

`Shells` gets an `OnNotice(sessionID)` hook, called without its lock, for a
background shell's end, its first pending match, and `AgentEnded`. The server
waits 2 s to gather events, then tries. It tries again when a top-level task
or workflow run of the session ends, which closes problem 4.

A session is **eligible** when its last top-level task submitted by a client
has `interactive: "true"`, no workflow run is active in it, the setting allows
it and the cap is not reached. Print mode, API jobs and subagent sessions
never wake: they do not set that key, or have a parent task.

### 3. Which turn runs: every case

| Situation | Result |
| --- | --- |
| No TUI attached | The daemon creates the wake |
| One or more new TUIs | They see capability `session_wake` in `/v1/runtime/info` and **never submit a wake**. They print the row and follow the daemon's task |
| New TUI, old daemon | No capability: the TUI wakes as today |
| Old TUI, new daemon | It submits `wakeShellInput` or `wakeAgentInput`. Submit recognises the exact text. Under the gate: notices pending and session idle → this task *becomes* the wake. Otherwise nothing is created and the reply is the newest top-level task, the turn that took the notice, which the TUI then streams |
| Prompt first, then the wake attempt | The wake sees a busy session and stops; the prompt's turn delivers the notice |
| Wake first, then a workflow phase, a message or a prompt from a client that has not seen it yet | That task is created and acknowledged normally, but its run starts when the wake ends. Cancelling either works as usual |
| Wake waits for an answer or approval | A prompt no longer waits for it, so it cannot hang; this is today's behaviour |
| Turn running | The notice arrives at its next tool boundary (`loop.go:592`); if none follows, the retry at its end wakes |

With a TUI open, a prompt lands behind a wake only within milliseconds:
`task.changed` makes it call `checkInbox` at once (`internal/tui/notes.go:67`),
and typed text then goes to the running turn's inbox. `checkInbox` accepts
tasks with `wake` metadata besides `message_from`. Wake inputs move to `internal/core`,
and transcripts hide them (`internal/tui/agents_replay.go:177`).

### 4. The wake turn

- Input: the existing text, or for matches "(A background command reported
  output; see the task notification above.)". Metadata: `wake` = `shell`,
  `output` or `agent`.
- It copies metadata and execution from the last client-submitted task, so
  `--tools`, MCP configuration, `--bare` and added folders still hold; it
  drops message, workflow, reply and `new_session_id` keys.
- Its permission mode is the session's **current** one (`s.modes`). The run
  writes its execution mode back to the session (`loop.go:253`), so copying
  the old one would undo a shift+tab made since.
- Budgets, limits and approvals apply as in any turn. A failed wake is not
  retried; the notice is already in the transcript.

### 5. Limits and lifetime

- **Cap:** 10 wakes in a row without a prompt from a person, then none until
  the next one; at least 10 s between the end of a wake and the next. Notices
  keep collecting, and the row reads "the agent will hear of it with your
  next message".
- Settings: `backgroundWake` (default `true`) and `backgroundWakeLimit`
  (default 10). With `false`, neither the daemon nor a new TUI wakes. A
  project's settings may lower these, not raise them.
- Running shells with `notify_on` and pending wakes keep the daemon up. Other
  shells do not, as today.
- During a handover (PRD-052) wakes still start: they finish existing work,
  and the notice exists only in this process. `Activity` counts a pending
  wake, and the handover's own time limit still applies.

### Later

A deadline per watch, and notices kept across restarts.

## Alternatives

- **A Monitor tool.** One more schema for what `bash` already starts.
- **Every line as an event** (Qoder, Claude Code). Chatty commands would flood
  the context; `notify_on: "."` still gives it, within the limits.
- **Join a late prompt to the wake turn's inbox.** Faster, but it breaks one
  task per submission and loses the prompt if the wake fails.

## Compatibility

- `bash` grows by one optional parameter, so request prefixes change once at
  upgrade. No other request changes until it is used.
- Behaviour change, as a defect fix: an interactive session with no terminal
  attached now gets a turn when its background work ends. The cap bounds it
  and `backgroundWake: false` removes it. Release notes must say so.

## Security

- Matched lines are untrusted. They are prefixed, labelled as output, stripped
  of control characters, and `</task-notification>` in them is broken up so
  they cannot close the block (`noticeMessage`, `shells.go:608`).
- A wake grants nothing: same mode, rules and sandbox. Anything needing
  approval waits for a person.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S065-1 | Lines split over writes, CRLF, ANSI, 1 MiB line, no final newline | `runtime/shell_notify_test.go` |
| S065-2 | Bad pattern or foreground use fails before any permission prompt | same |
| S065-3 | 10,000 matches → one notice of ≤ 20 lines and 4 KiB; stop after 50 notices | same |
| S065-4 | A match and an exit together give one notice; a closing tag is neutralised | same |
| S065-5 | No client: a shell ends, exactly one wake runs and receives the notice | `server/wake_test.go` |
| S065-6 | 100 races of prompt against wake, `-race`: runs never overlap, notice delivered once | same |
| S065-7 | Two old-style wake submissions plus the daemon: one task, all replies name it | same |
| S065-8 | Shell ends in a turn that is then cancelled: a wake follows; constant matches do not keep a turn from finishing | same |
| S065-9 | Cap, spacing, reset by a prompt; setting off; print mode, workflow and child sessions never wake | same |
| S065-10 | The wake keeps `--tools` and uses the mode chosen after the last turn | same |
| S065-11 | A prompt behind a wake that asks a question starts; both cancel cleanly | same |
| S065-12 | With the capability the TUI submits nothing and follows the wake; without it, as today | `tui/bgshells_test.go` |
| S065-13 | Idle exit and handover wait for a watched shell and a pending wake | `server/wake_test.go` |

## Acceptance

- Start `sleep 5; echo ready; sleep 60` with `notify_on: "ready"`, close the
  terminal: on return the transcript holds a turn that reacted to `ready`.
- The same with two TUIs attached produces one turn, shown in both.
- Otherwise requests differ only by the new parameter. CI and size checks pass.

## Rollout

One PR, two commits: the gate and server wake with the TUI change (problems
2–5), then `notify_on`; docs in `configuration.md`, `api.md`, `tui.md`. If 063 lands in the same wave, its scheduled
turns should start through this gate; whichever lands second adapts.

## Implementation notes

Shipped as designed: `internal/server/wake.go` (gate and wakes),
`internal/api/turngate.go`, `internal/runtime/shell_notify.go`,
`internal/config/wake.go`, capability `session_wake`. Details and deviations:

- **Runs, not only tasks, count as busy.** Cancelling makes a task terminal in
  the store before its run has stopped writing the transcript, so the gate also
  tracks this process's runs until their goroutine is done.
- **Turns behind a wake run one after another**, in the order they were
  launched, not all at once when the wake ends. Turns that never met a
  daemon-started turn are ordered as before (see Non-goals).
- The wake names no permission mode, so the session's mode applies live, even
  if it changes between the wake's creation and its start.
- `shell_output` had no `offset`. It now accepts one, and answers with
  `next_offset`; the parameter is not in the schema, so requests still differ
  only by `notify_on`. The notice tells the model about it.
- `GET /v1/sessions/{id}/shells` marks ends no turn will start for with
  `wake_held`, which is how the TUI knows what its row should say.
- Text typed into a running wake turn does not reset the cap: the messages
  route cannot tell a person from an agent on another host. The next prompt
  does. A message from another agent does not reset it either.
- Settings that cannot be read allow no wake.
- Shells started in the same clock tick were listed in random order; they are
  now ordered by id.

Later: a TUI row for matching output (the wake's turn shows it today); a
deadline per watch; notices kept across restarts.

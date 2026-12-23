# PRD-048: Live output for running commands

Status: proposed · Wave: 2 · Depends on: 046 (ring log) · Enables: —

## Problem

1. **A running foreground command is a black box.** While `bash` runs, the
   TUI row shows the command, a spinner and `(ctrl+b to run in background)`
   (`internal/tui/bgshells.go:186`). Output is written to the shell's live
   log (`internal/runtime/shells.go:128-131`) but never surfaced as events:
   the runtime emits only `tool.start` and `tool.end`
   (`internal/runtime/loop.go:1363-1393`). For a 4-minute build the person
   cannot tell progress from a hang, and interrupts healthy runs.
2. **The background dialog re-downloads everything.** With a shell's page
   open, the TUI polls `GET /v1/shells/{id}` every second
   (`shellPollEvery`, `bgshells.go:57`; `loadShellDetail`, `:201-212`), and
   each response carries the whole log, up to 1 MiB
   (`ShellInfo.Output`, `shells.go:50-52`, `:187-191`) — up to ~1 MiB/s of
   JSON decoding on the UI's message path for a chatty command.
3. **`onlybash run`, print mode and `task watch`** likewise show nothing
   until the tool ends.

## Goal

The person sees the last few lines of a running command, updating at a
steady, bounded rate, in the TUI and the CLI; following a shell's output
costs O(new bytes).

## Non-goals

- A full terminal emulator (no cursor addressing, no colours beyond what the
  existing renderer strips/keeps).
- Sending live output to the model (the result is unchanged).
- Interactive stdin to running commands.

## Design

1. **Offset reads on the log.** The ring log (PRD-046) tracks `total` bytes
   written. Add `ReadFrom(offset) (data []byte, next int64, gap bool)`:
   bytes from `offset` to now, or from the oldest retained byte with
   `gap=true` if `offset` has been overwritten.
2. **API.** `GET /v1/shells/{id}?offset=N&max_bytes=M` returns
   `{output, next_offset, gap, status, …}` with only the new bytes;
   without `offset` the response is unchanged (whole log). Client:
   `GetShellFrom(ctx, id, offset)`.
3. **Event: `tool.output`.** While a foreground `bash` runs, a per-shell
   ticker (every 250 ms, only when bytes arrived) emits
   `tool.output {tool_call_id, shell_id, tail, total_bytes}` where `tail` is
   the last ≤ 8 lines / ≤ 2 KiB of the log (ANSI stripped, `\r` progress
   lines collapsed to their final state). The event is a stream frame only:
   it is delivered over SSE but not persisted in the session event log
   (PRD-029 keeps stream frames in a bounded tail, so replays after a
   reconnect show the latest tail). At most 4 events/s per call bounds the
   cost regardless of output volume.
4. **TUI.** The running bash row renders the latest `tail` under the
   command, dimmed, at most 5 lines (`⎿` connector style of other result
   rows), replaced in place on each event. On `tool.end` the live tail is
   removed and the normal result row is drawn, so the final transcript is
   identical to today's. ctrl+o on a running row opens the shell's page.
5. **Background dialog.** The shell page keeps `next_offset` and polls with
   `?offset=`, appending to a local bounded buffer (1 MiB, ring); a `gap`
   shows `… earlier output dropped …`.
6. **CLI.** `onlybash run` and print mode with `--verbose` print the tail
   lines to stderr, rewritten in place on a TTY and appended (deduplicated by
   `total_bytes`) otherwise; `stream-json` emits `tool.output` events.

## Alternatives

- **Push every byte.** Unbounded event volume; the TUI shows five lines.
- **Poll the shell from the TUI for foreground calls too.** Adds a polling
  loop per running call; the event rides the stream the TUI already has.

## Compatibility

`tool.output` is a new event type; older clients ignore unknown types.
`GET /v1/shells/{id}` without `offset` is unchanged. The final transcript
rows are unchanged.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S48-1 | Ring `ReadFrom`: exact bytes for offsets inside the window; `gap` when overwritten (property test) | `internal/runtime/ringlog_test.go` |
| S48-2 | A command printing a line every 50 ms for 2 s emits 6–9 `tool.output` events, each with the latest lines; a silent command emits none | `internal/runtime/live_output_test.go` |
| S48-3 | 10 MiB burst: ≤ 4 events/s, each ≤ 2 KiB | same |
| S48-4 | `?offset=` returns only new bytes; `gap` after wrap; no `offset` returns the full log (back-compat) | `internal/api/routes_shells_test.go` |
| S48-5 | TUI renders the tail under the running row and the final transcript equals the no-live-output golden | `internal/tui/live_output_test.go` |
| S48-6 | Background page polling transfers O(new bytes): counting server over 30 polls of a chatty shell | `internal/tui/bgshells_test.go` |
| S48-7 | `\r` progress bars collapse to their last state | `internal/runtime/live_output_test.go` |

## Acceptance

- Live tmux capture of `go test -v ./...` in the TUI showing the moving
  tail, saved under `evidence/`.
- Background page bytes per poll ≤ new output + 512 B overhead (S48-6).
- `go test -race ./internal/runtime ./internal/api ./internal/tui` passes.

## Rollout

After 046. One PR across `internal/runtime`, `internal/api`,
`internal/client`, `internal/tui`, `cmd/onlybash`. Document `tool.output` in
`docs/protocol.md`, `?offset=` in `docs/api.md`, the live tail in
`docs/tui.md`.

## Implementation notes (wave 2)

- `shellLog.ReadFrom` and `Shells.ReadOutput` give offset reads;
  `GET /v1/shells/{id}?offset=&max_bytes=` returns `next_offset` and `gap`
  (`TestShellsReadOutput`, `TestShellOffsetParams`); `client.GetShellFrom`.
- `tool.output` is emitted from the foreground wait at most every 250 ms when
  output grew (`TestLiveOutputEvents`, `TestLiveTail` for escape and `\r`
  handling).
- TUI: up to 5 newest lines under the running Bash row, removed at
  `tool.end` (`TestLiveTailUnderRunningRow`); the Background page polls by
  offset and merges (`TestMergeShellOutput`).
- CLI: `onlybash run --verbose` and `-p --verbose` with text output print the
  new lines of each tail to stderr (`tui.LiveOutput`, `TestLiveOutputLines`,
  `TestRunVerboseLiveOutput`, `TestPrintVerboseLiveOutput`). They are appended
  on a terminal too, not rewritten in place, so they cannot overwrite the
  answer streaming to stdout. A line redrawn with `\r` is printed again at
  most every 5 s, and in its last state. `json` and `stream-json` output are
  unchanged: `-p` stream-json does not carry `tool.output`.
- What was not sent yet when the command ends (or times out, or is
  interrupted) is sent once, before `tool.end`, so a failing command's last
  lines and a quick command's output are shown (`TestLiveOutputAtEnd`,
  `TestVerboseShowsLastLines`). Nothing is sent when no new text is visible:
  a command costs at most one event more, with a tail of at most 8 lines from
  the last 2 KiB.
- Retention (card #136), instead of design point 3's stream frame, whose shared
  64 KiB tail output would have emptied of the answer's text: each event
  replaces its call's previous one in the store (`store.outputEvents`,
  `TestMemoryOutputEvents`, `TestPostgresOutputEvents`). The session log
  rewrites its last lines in place and holds none of a finished call
  (`TestSessionLogOutputEvents`). In memory and in PostgreSQL the last 8
  finished calls of a task keep theirs, so a reader or a polling server that is
  late by a few calls still gets a command's last lines. Sequence numbers are
  assigned as before; readers see gaps. A ten-minute command that prints all
  the time stored 2,400 events (2.1 to 5 MB) and now stores one.
- Limits: a client that was away gets the newest lines, not those that went by.
- `-p --goal-max --verbose` (card #175) follows each phase's task and its
  subagents (`tui.LiveTasks`, `TestLiveTasks…`, `TestGoalFlowPrintLive`):
  every line starts with its owner, and while several commands print, each
  has one turn every 2 s. Goal checks send no `tool.output`, so they are not
  shown.
- Not done: no tmux capture yet.

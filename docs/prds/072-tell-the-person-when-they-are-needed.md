# PRD-072: Tell the person when OnlyBash needs them

Status: implemented · Wave: — · Depends on: — · Enables: —

Research: [054, update of 2026-12-23](054-other-harnesses-study.md#update-2026-12-23);
Claude Code [notifications](https://code.claude.com/docs/en/terminal-config) and
[`preferredNotifChannel`](https://code.claude.com/docs/en/settings-reference);
Codex [`tui.notification_condition`](https://developers.openai.com/codex/config-reference);
Kitty [OSC 99](https://sw.kovidgoyal.net/kitty/desktop-notifications/);
Ghostty [OSC 9](https://ghostty.org/docs/vt/osc/9).

## Problem

1. A turn can take many minutes, so people switch to another window. Nothing
   tells them when it ends (`finishTurn`, `internal/tui/app.go:2231`).
2. A permission prompt, a question or a plan stops the work until someone
   looks (`openQuestions`, `internal/tui/questions.go:61`). A question asked
   in the first minute can cost an hour.
3. `preferredNotifChannel` is accepted and does nothing
   (`internal/config/claudecode.go:50`), so someone who brings Claude Code
   settings believes it is on.

## Goal

When the terminal client finishes, stops with an error or asks something while
the person is away, their terminal tells them once.

## Non-goals

- Notifications from `-p`, `--bg`, the daemon or a phone.
- Sounds, a command to run, or the `Notification` hook.
- Starting `notify-send`, `osascript` or another program: over SSH it would
  notify the wrong machine.

## Design

### 1. When

| Event | Text |
| --- | --- |
| The session has nothing left to do | `OnlyBash finished in <folder>` |
| The turn ended with an error | `OnlyBash stopped with an error in <folder>` |
| A permission prompt, question or plan opened | `OnlyBash needs an answer in <folder>` |

"Nothing left to do" is not each `finishTurn`: no queued message, no goal still
being pursued, no goal-max phase to come and no background agent at work. A goal
that is reached or paused counts as finished. The call goes where a live result
is handled (`resultMsg` in `Update`), not into `finishTurn`, because agent
replays (`internal/tui/agents_replay.go:212`) use that function too. A turn
the person interrupted does not notify.

### 2. Away

The program starts with `tea.WithReportFocus()`, so the terminal reports when
it loses and gains focus. Away means:

- the last report was "focus lost"; or
- no report has ever come (the terminal has none, or tmux without
  `focus-events on`) and no key was pressed for 30 seconds.

One notification of each kind is sent per absence. A key press or a focus
report ends the absence.

### 3. How

`preferredNotifChannel` gets Claude Code's values and meaning, from any
settings file:

| Value | Sends |
| --- | --- |
| `auto` (default) | a desktop notification in iTerm2, Ghostty and Kitty; nothing elsewhere |
| `terminal_bell` | BEL, in any terminal |
| `iterm2`, `iterm2_with_bell` | OSC 9, and BEL for the second |
| `ghostty` | OSC 9 |
| `kitty` | OSC 99 |
| `notifications_disabled` | nothing, and focus reporting is not switched on |

An unknown value acts as `auto` and is named by the settings warnings. Claude
Code's special case for Terminal.app (the bell when the audible bell is off) is
left out: it needs another program to find out.

`auto` recognises a terminal by `TERM` (`xterm-kitty`, `xterm-ghostty`),
`TERM_PROGRAM`, `LC_TERMINAL` (iTerm2, when SSH forwards it) or
`KITTY_WINDOW_ID`. Inside tmux an OSC sequence is wrapped in tmux's passthrough,
which works only with `allow-passthrough on`; the docs recommend
`terminal_bell` there, which tmux shows by itself.

The bytes go to `/dev/tty` in one write, as `osc52` does
(`internal/tui/turn_cmds.go`), from a `tea.Cmd`, so a slow terminal cannot
block the screen. As with `osc52`, Windows sends nothing for now.

## Alternatives

- **Always notify, also when focused.** Codex offers it; it is noise.
- **The bell by default.** Works everywhere, and annoys everywhere.
- **Notify from the daemon.** It has no terminal, and may be on another machine.

## Compatibility

People with iTerm2, Ghostty or Kitty get notifications after the upgrade
without asking, as in Claude Code; one setting turns them off. Other terminals
change nothing. A `preferredNotifChannel` that was ignored starts to work: it
sends text to the terminal and runs nothing.

## Security

The text is fixed, apart from the folder's base name. That name can come from a
repository, so control characters are removed and it is cut at 40 characters;
otherwise a folder name could carry an escape sequence. Nothing of the
conversation is included, since notifications show on lock screens.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S72-1 | The bytes for each channel, with and without tmux; a folder name with ESC and BEL in it | `internal/tui/notify_test.go` |
| S72-2 | `auto` picks the channel from the environment; an unknown terminal gets nothing | `internal/tui/notify_test.go` |
| S72-3 | Focus lost, then a turn ends: one notification. Focused: none. Focus back and lost again: one more | `internal/tui/notify_test.go` |
| S72-4 | No focus report ever: only after 30 s without a key (fake clock) | `internal/tui/notify_test.go` |
| S72-5 | A queued message, an active goal, an interrupt and an agent replay do not notify; a permission prompt does | `internal/tui/notify_test.go` |
| S72-6 | Focus reports split across reads never reach the composer as text | `internal/tui/input_escape_test.go` |

## Acceptance

In Ghostty, Kitty and iTerm2, and with `terminal_bell` in tmux: start a turn,
switch windows, and see one notification when it ends and one when it asks.
After exit the terminal no longer reports focus.

## Rollout

One PR. Docs: `configuration.md` (the setting), `tui.md` (tmux). **Later:**
Windows, the `Notification` hook (added with card #263), a time before a prompt notifies.

## Implementation notes

`internal/tui/notify.go`. What differs from the design above:

- **Where.** `finishUpdate` compares the model before and after each update. Work
  that ends (turn, goal, goal-max, compaction, `!` command, background agent) and
  a question that opens are both seen there, so no path had to be hooked one by
  one. Agent replays never pass through it.
- **"Finished" waits 3 seconds**, because a waiting message or a background
  agent's answer may start the next turn at once.
- **A recognised terminal outside tmux is taken to have the focus** until it
  reports otherwise. The 30-second rule would notify people who are watching.
- **Output goes to the client's own output**, not `/dev/tty`, so nothing can be
  written when that is not a terminal. Windows needs no exception then:
  `terminal_bell` is sent there too, but that is untested.
- **An unknown value** acts as `auto`; `onlybash config check` and `config set`
  name it. There is no message at start.
- **`auto` in GNU screen** sends nothing: it does not pass the sequences on.
  Inside tmux, Ghostty is recognised by `GHOSTTY_RESOURCES_DIR`.
- In a terminal that never reports focus, someone who watches for 30 seconds
  without a key is taken for absent.
- **Checked** by running the binary on a pseudo-terminal with a fake provider: one
  sequence in Kitty, Ghostty and (wrapped) tmux, none in a plain xterm or when
  switched off, with a folder name that carries an escape sequence; focus
  reporting is off again after exit. No real terminal or tmux was available.

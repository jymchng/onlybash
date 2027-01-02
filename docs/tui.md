# OnlyBash TUI — visual language

## Starting a conversation

Run `onlybash` from the directory you want the agent to work in. A quoted prompt starts the first turn immediately. The following commands illustrate separate ways to use the client.

```sh
onlybash "Where does this project validate task transitions?"
onlybash --continue "Show me the corresponding tests"
onlybash --resume
git diff --cached | onlybash -p "Write a one-line summary"
```

Use `/model` to change the model of the conversation on screen. Enter saves the choice as the default for new sessions and applies it here; Tab (or ctrl+s) applies it to this session only, leaving the default alone. `←` and `→` choose the [effort](configuration.md#reasoning-effort) for the marked model; what applies the model applies and saves it too, `max` for this session only. In a long conversation it may first ask, as [below](#a-change-that-costs). The session keeps its choice across renders, reads and restarts. Resuming a conversation reuses its existing agent and the session's model.

With `-p`, the prompt argument comes first and piped text follows on a new line. The final assistant text goes to stdout. A failed turn returns a nonzero exit status. Use `--max-budget-usd` with a positive amount to cap the cost of a print-mode task.

`/btw <question>` and `/recap` are answered from a throwaway copy of the
conversation with no tools, which is deleted afterwards; neither joins the conversation. `/btw` has a
[sheet of its own](#side-questions). `/branch`
continues in a copy of the conversation and names the original to resume.
`/statusline` has the agent write a status line, or sets a command: see [Status line](#status-line).
The setting `fileSuggestion` lists the files after `@` with a command of yours: it gets
`{"query": "src/ma"}` on stdin, in the project's folder, and prints one path a line; the
first 15 are offered, in its order. It has five seconds, and one runs at a time.
`"respectGitignore": false` keeps OnlyBash's own list and adds the files that
`.gitignore` names.
`/plan` has the agent write a plan first: for the text after it, or else for your next prompt. In a
window of 110 columns or more, where the plan stands beside the conversation, the permission mode
stays as it is, as in Claude Code's sidebar: while it plans, the agent may do all that this mode
allows, edits included. In a narrower window, and with a screen reader, `/plan` turns on plan mode,
in which nothing can be changed; `Shift+Tab` and `--permission-mode plan` turn it on everywhere. In plan
mode `/plan` alone shows the latest plan the agent proposed. `/plan open` opens that plan in
[its panel](#the-plan-beside-the-conversation). `/color`
colours the prompt bar for this session. [`/tasks`](#tasks) lists the
background work. `/reload-skills` refetches skills. `/doctor` runs
`onlybash doctor` and prints its report under the command, without a model. `/doctor fix`
has the agent go through what it found: it shows each change and asks about it, one question
for one change. Sign-ins, keys and restarts it leaves to you.
`/doctor prompt-audit` looks for [stale or contradicting instructions](skills-and-mcp.md#doctor-prompt-audit).
`/import` lists what you set up for Claude Code, Codex, Gemini CLI or Cursor, to mark with Space and
[bring over](skills-and-mcp.md#importing-from-claude-code-codex-gemini-cli-and-cursor) with Enter.
`/changelog` (also `/release-notes`) lists the releases
with what each brought, as Claude Code; see "Updating" in
[configuration.md](configuration.md#updating). `/keybindings` creates `~/.onlybash/keybindings.json`,
reads it again and lists the [bindings](#keybindings).
`/theme` opens the [colour themes](#themes) and `/theme <name>` switches and saves it.
`/rewind`, or `Esc Esc` on an empty prompt, opens the list of your prompts in place
of the prompt box, the newest marked, with what each turn changed (`3 files +42 -17`,
`no code changes`, or `code changes unknown`). `↑`/`↓`, `PgUp`/`PgDn` and `Home`/`End`
move, `Enter` opens the menu for a prompt, and `Esc` goes back a step and leaves
nothing in the conversation; what you type closes the list and goes into the prompt.
After `/clear` the first row is the conversation before: `Enter` resumes it.
The menu, which `/rewind <n>` opens directly: restore files and conversation,
the conversation or the files, or summarize the conversation from there or up
to there. A summary takes the place of those messages and leaves the rest word
for word, like a `/compact` of one part; on its row you can type what it should
mind before you press Enter, a number chooses a row at once, and Esc ends a
summary that is being made. From there, the prompt is back in the input. What it
costs is in `/usage`. `/rewind <n> conversation` cuts the conversation back to
before prompt n without the menu, putting it back in the input; files are left
as they are. The todo list goes back with the conversation; one from before a summary whose messages are gone is emptied.
Prompts from before a summary (`/compact`, a full context or this menu) are in the list too: going back to one
brings the messages before it back and drops the summary. A prompt that is summarized cannot be summarized again.
`/rewind <n> files` puts back
the files the turns since prompt n changed, and `/rewind <n> both` does both.
Either opens a sheet in place of the prompt box that lists the files it would
restore and delete; Enter applies, Esc leaves. Files that changed since (your
own edits, or another conversation's) are listed with the reason, and the
sheet asks whether to leave them (the default) or replace them too. `/rewind
undo` brings back what the last restore replaced, or the messages of the last
summary, whichever came later; what you said since stays. When a restore stops half way
(a full disk), the answer names the files that are back and those that are not;
the same command again restores the rest. See "File snapshots" in
[configuration.md](configuration.md#file-snapshots) for what is covered.
`/resume` opens a picker of the project's other conversations; `/resume <n>`
(1 is the newest), an ID or an exact title switches at once, and other text
opens the picker with it as the search; `Ctrl+E` there archives one (see
[Reopening a conversation](#reopening-a-conversation)). `/diff` lists the changed files, see [The changes](#the-changes-diff); `/init` asks for an AGENTS.md.
`/permissions` opens Claude Code's permissions dialog: tabs Recently blocked,
Allow, Ask, Deny and Workspace (←/→; it opens on Allow). Typing searches the
rules; ↓ moves into the list; Enter on `Add a new rule…` asks for the rule
(a tool name, optionally with a specifier in parentheses) and then where to
save it: project local settings (`.onlybash/settings.local.json`), project
settings (`.onlybash/settings.json`, offered for ask and deny only, since a
committed file's allow rules do not apply) or user settings. Enter on a rule
offers to delete it (`No, cancel` first; rules from managed settings or
`--allowed-tools`/`--disallowed-tools` cannot be deleted there). Workspace
shows where the session started and adds or removes working directories for
this session. Recently blocked lists the commands auto mode blocked, which can be approved
there for one retry (`r`, or Enter for later; see
[What auto mode blocks](configuration.md#what-auto-mode-blocks)), the hosts that the
sandbox did not let commands connect to ([Allowed hosts](configuration.md#allowed-hosts)), and, not
approvable, the tool calls a rule or the sandbox
refused in this conversation. Esc clears the search, then closes; what
changed goes to the transcript (`⎿ Added allow rule …`), nothing when
nothing did. On a blocked command `a` adds an allow rule for exactly it and asks where to
save it; not for a line with several commands or a `*`. Auto mode, the last tab, lists your entries for
[auto mode's judge](configuration.md#auto-mode), adds one (the list, then your words) and
deletes one; entries from managed settings and `--settings` are only shown. It is
not there when auto mode is disabled. `/permissions list` prints the mode, its
shift+tab cycle and the rules as text; `/permissions allow|ask|deny <rule>`
saves a rule to the project's `settings.local.json` (`--user` for user
settings) and `remove` deletes one.
`/context` draws the context in use against the autocompact threshold, by
category (estimated from sizes, scaled to the provider's total). Below it says what would
help when an instruction file, the tools of MCP servers or one tool result takes 5% or more, or when
80% is in use. `/context all` lists every instruction file, the MCP servers and the ten largest tool results.
The start and `/status` say it when the index of auto memory is longer than the 200 lines or 25 KB that are read.
`/effort LEVEL` sets the reasoning effort of the next turns and saves it for the
model in use, so new sessions start with it. `/effort LEVEL --session` and
`/effort max` are for this session only, `/effort auto` removes the saved level,
`/effort ultracode` has the model plan [workflows](workflows.md#ultracode) in this session,
`/effort status` says the level and where it comes from, and `/effort` alone opens a slider:
`←/→` picks a level, `Tab` turns ultracode on or off, `Enter` saves,
`s` is for this session only, as `max` always is. A level that the model does not take is dim, with
the one it runs as; above `maxEffortLevel` there is none, and a line says so. `Custom…` below (`c`, or `→`
from `max`) takes [a level of your provider's own](configuration.md#a-level-of-your-own): type it, then `Enter`, or `ctrl+s` for this
session only; `←` goes back. `/effort` and a space list the levels above the prompt, each with what it is for, and with `auto`
and `ultracode`: `↑/↓` mark one, `Enter` takes the marked one, `Tab` completes it, `Esc` closes the list. Letters narrow it.
While none is marked `Enter` sends what is typed, so a level of your provider's own can still be typed there. A new session, and each change, shows the level above the prompt for a few seconds, and the first
line names it once one is chosen. A `maxEffortLevel` that is set while the program runs is read with the next turn: the first line and the
[status line](#status-line) then have the level that is really sent. In [screen reader mode](#screen-reader-mode) `/effort` says the level and the choices in words
([the order](configuration.md#reasoning-effort)); it may
[ask first](#a-change-that-costs).
`/add-dir <path>` adds a working directory (`--add-dir`), and `/copy [n]`
copies the latest (or nth latest) answer to the clipboard through the system
clipboard tool and OSC 52. An answer with code blocks or quotes opens a list
first: all of it, or one block without its marks. Enter copies, `w` writes it
to a new file in the temporary folder. The last row, or `"copyFullResponse":
true`, copies everything from then on without the list.

`onlybash --disable-slash-commands` turns the command menu, slash commands
and skills off: text starting with `/` is sent to the model as typed.

### Select and copy

Drag over the conversation to mark text. When you let go, it is copied: through
the system clipboard tool, tmux, and OSC 52, like `/copy`. The text comes
as it was said. Lines that were only wrapped are joined, and glyphs, margins and
colours are left out. At the top or bottom edge the view scrolls on.

- A second click marks the word, path or address, a third the line.
- `Shift` with the arrow keys, `Home` or `End` makes the marked part longer or
  shorter, and so does a click with `Shift`, where the terminal passes it on.
- `Ctrl+C` copies what is marked, and does not interrupt. `Esc` and the keys that scroll
  leave it marked; any other key takes the mark away.
- `"copyOnSelect": false` (or `/config`) copies with `Ctrl+C` only.

For the terminal's own selection hold `Shift` while you drag (iTerm2: `Option`,
Terminal.app: `Fn`). The first copy says so. `ONLYBASH_DISABLE_MOUSE=1` leaves
the mouse to the terminal for good; then the wheel does not scroll here, but `PgUp` and `PgDn`
do. `ONLYBASH_DISABLE_MOUSE_CLICKS=1` takes only the wheel.

### Click

Every click has a key that does the same.

| Click on | What it does | Key |
| --- | --- | --- |
| the prompt | puts the cursor there, also in a wrapped line or another line of the prompt | `←` `→` `↑` `↓` |
| a row of the `/` or `@` menu | takes it | `↑` `↓` `Enter` |
| a file in the list above a `!` line | puts it into the line, which does not run yet | `↑` `↓` `Tab` |
| a prompt in the `Ctrl+R` list | puts it into the prompt | `↑` `↓` `Enter` |
| an option of a question, a row of a list (`/model`, `/resume`, `/permissions`, …) | chooses it. A box is marked or cleared, `Next` goes on, and the row for your own text waits for it | `↑` `↓` `Enter` |
| a setting in `/config` | the next value, or the list it is chosen from | `Enter` |
| a session in the [agent hub](#agents) | opens it; with a task typed the cursor only goes there, and with a reply or a new name typed nothing happens | `↑` `↓` `Enter` |
| a step of the slider of `/effort` or `/autocompact`, or the line above it | goes to it; `Enter` saves | `←` `→` |
| `Ultracode` beside the slider of `/effort` | switches it | `Tab` |
| `↑ 3 more`, `↓ 3 more` in a list | goes to that end and chooses nothing | `↑` `↓` |
| an underlined path in an answer or a call | shows the file [beside the conversation](#a-file-beside-the-conversation) | `Ctrl+X` `F` |
| a result that is cut (`… +7 lines`), its call, or what a `!` command wrote | opens it in place, and closes it again | [`Ctrl+O`](#transcript-view) shows everything |
| `Ran 3 shell commands (ctrl+o to expand)`, a long error | opens it; a group closes with a click on its first row | `Ctrl+O` |

The wheel over a list moves its cursor, and over the answer of `/btw` or the preview of `/resume` it
scrolls that, and over a slider it does nothing; elsewhere it scrolls the conversation.

<a id="scroll-speed"></a>
**Scroll speed.** `/scroll-speed` opens a slider for the lines that a notch of the wheel moves,
from 0.25 to 10. Turn the wheel while it is open to try it; `Enter` saves it for you, `r` goes
back to the default of 3, `Esc` changes nothing. `/scroll-speed 5` and `/scroll-speed default`
do it without the slider. It is kept as `env.ONLYBASH_SCROLL_SPEED` in your `settings.json`, which
takes any number up to 20. Take less than 1 where your terminal sends many notches for one turn.
A wheel that you turn fast goes up to three times as far with each notch, and at the usual speed
again after a short pause. `"wheelScrollAccelerationEnabled": false` turns that off; Terminal.app,
Ghostty and Rex speed up by themselves, so there it is off unless you set `true`.

A click approves nothing by accident. A question that has just come up takes no click for
0.7 seconds, like no key, and the second click of a double click chooses nothing. Nor does the
click that only brings the window to the front, where the terminal says when that happens.
Where it does not (tmux without `focus-events on`, for one), the first click on an option that
lets something run (a command, a plan, a hook, a server, a plugin) only goes to it, and the next
one chooses.

### A change that costs

A provider keeps a long conversation in its cache, and reading it from there is
much cheaper. Another model does not have it, and with many models another
effort does not either: the next request reads all of it again. So `/model` and
`/effort` ask first, as Claude Code does:

```
  Change the model to claude-opus-5-6?

  The provider has 182.3k tokens of this conversation in its cache. Each model
  has a cache of its own, so the next request reads them again without it:
  about $1.14 instead of $0.02.

  enter to change · esc to keep gpt-5.6
```

The tokens are what the provider reported for the last answer. The amounts need
both models' prices in [`modelPricing`](configuration.md#prices-and-costs) and are
left out without them. After esc nothing has changed. There is no question

* below 50,000 cached tokens, or when the provider reports none;
* once the cache has expired: five minutes after the last answer, or as long as
  [`promptCacheTTL`](configuration.md) says;
* for the model that gave the last answer, or a level that this model runs at
  anyway or does not take;
* for the effort of models whose cache is not known to depend on it
  ([which do](configuration.md#reasoning-effort));
* in a conversation that has had no answer in this terminal yet (just resumed,
  or opened from the agents hub), and after `/clear`, `/compact` or `/rewind`.

## Working with a goal

Enter a condition you can verify. The confirmation appears immediately below the command.

```text
❯ /goal the README explains how to run tests
  ⎿  Goal set: the README explains how to run tests
```

The footer shows `◎ /goal active` while the turn runs. After a successful turn, OnlyBash checks the condition against the conversation. If more work is needed, the next turn receives the checker's reason. When the check succeeds, the transcript shows `✔ Goal achieved` and the indicator disappears.

A condition has at most 8,000 characters and may name a limit of its own: `/goal all tests pass, or stop after 20 turns`. The checker is told how many turns and how much time went by. When only the limit was reached, the transcript shows `◎ Goal ended by its own stop rule` with what is still missing. When the checker is certain that nothing can meet the condition, the goal ends with `✘ Goal cannot be met` and the reason.

The goal belongs to the session, not to the terminal: it is stored on the session (`PUT /v1/sessions/{id}/goal`), so another terminal showing it (`onlybash agents` → the session, `onlybash attach`, `--resume`) shows `◎ /goal active` and the `/goal` sheet ("driven by another terminal"), and `/goal clear` there stops the loop in the terminal that set it at its next check (`◎ Goal cleared from another terminal`). In a [session that you open](#opening-another-session) `/goal` is that session's, like every command. `/goal`, `/goal clear` and `/goal <condition>` act at once during a turn. A goal also goes on without a terminal: when the session is in the background (`/background`, or you open another one from it, or leave one that you attached to), the daemon checks it and starts the next turns, also after a restart of the daemon, and every terminal that shows the session shows each check and how the goal ended. Esc pauses it there too, your next message takes it up (one from a program of the agent or from another conversation does not), and it pauses after eight answers in a row that used no tool. A limit per turn (turns, budget) counts anew for each turn of the goal, so the only limit of the whole is one in the goal's own words (`or stop after 20 turns`), also with no terminal open. While a goal is active its next turn runs in the session's own permission mode, also after a message from an agent in a stricter mode. Quitting a terminal that drives the goal of an ordinary conversation marks it `paused`. The terminal that opens the conversation next (`--continue`, `--resume`), while no other has it open, takes the goal over, also after the first one was killed: it says so, and goes on with your next message; turns and time count anew. Open `/goal` during a turn to inspect the condition. Esc closes that sheet. In the main conversation, Esc interrupts the turn and pauses the goal. When the provider fails or cannot be reached, the goal stays active and tries again by itself after 30 seconds, 2 and 5 minutes (`◎ /goal waits · tries again at …`; Esc pauses it); then it pauses. After a temporary provider rate limit, the transcript explains the pause and the composer reads `Resend your message to try again`. Quota exhaustion (`usage_limit_reached` or `insufficient_quota`) instead tells you to check provider limits, wait for the reset, or use `/model`; resending immediately does not restore quota. Send a message to resume, or use `/goal clear` (`stop`, `off`, `reset`, `none` and `cancel` too) to discard the condition. Clearing a goal ends its automatic continuation and leaves the conversation available.

### Without the terminal

`/goal` works as the prompt of `-p`, for a script or a CI job:

```sh
onlybash -p "/goal go test ./... passes, or stop after 10 turns" --permission-mode auto --max-budget-usd 5
```

The command ends when the check says that the condition holds, that a limit in it was reached, or that it can never hold; also after eight
continuations in a row without a tool call, as with a [Stop hook](configuration.md#hooks) (`ONLYBASH_STOP_HOOK_BLOCK_CAP`). It then prints the last
answer, once. `--verbose` shows each check on stderr, as a terminal does by itself. With `--output-format stream-json` the reason of a check that found something missing is a
`user` line that begins with `Stop hook feedback:`. All of it is one run: `--max-turns`, `--max-budget-usd` and `Ctrl+C` end it, and the
checks count in its cost.

The exit code is 0 also when the goal was not reached; stderr then says `Goal ended by its own stop rule`, `Goal cannot be met` or `Goal not met`, with the reason. It is 1 when the check
cannot be made: the provider fails, or the model gave no verdict three times in a row. Give the goal a limit: without one a goal that is never met goes on until a budget ends it.
The check waits until background agents and commands have ended. A goal may name a skill, as in `onlybash -p "/goal /board BOARD.md"`: the model loads it.
The goal is not shown in other terminals, and `/goal` as text from standard input is a text like any other.

## Goal-max (`/goal-max`)

`/goal-max <intent>` starts a goal-max run on the session: the daemon
clarifies the intent, decides an ordered goal list, then implements and
verifies one goal at a time, and ends with a summary. Each phase is a turn
the terminal streams like any other; its prompt is not shown.

```text
❯ /goal-max add rate limiting to the public API
■  Goal-max started · clarify
◆ Clarify
■  Clarification recorded
◆ Decide goals
■  3 goals
◆ Goal 1 of 3 · Implement · Add the limiter middleware
  …
✔ Goal-max complete (45s · 9 phase turns) · 3 verified
```

A phase's rows always land after that phase's turn, also in a terminal that
follows behind fast phases or attaches mid-run. While a run is active,
`◆ goal-max · implement · goal 1/3 · attempt 1/5 (2m)` sits flush right
above the prompt.

| Command | Does |
| --- | --- |
| `/goal-max` | Opens the Goals tab (↑↓ select · enter details · `a` add · `e` edit · `m` move · `s` skip · `p` postpone · `d` delete · `f` first · esc close) |
| `/goal-max status` · `goals` | The run's state; the goal list |
| `/goal-max pause` · `resume` · `cancel` | Pause lets the phase turn finish; cancel asks first and keeps the goals |
| `/goal-max add <text>` · `edit` · `move` · `skip` · `postpone` · `delete` · `first` | Change the list while a run is active; the running phase turn is told at its next tool call |
| `/goal-max check <N> <command>` · `check <N> clear` | Goal N is verified only if the command exits 0 ([reference.md](reference.md#goal-max-without-the-tui)); while a run is active |

Permission changes with Shift+Tab apply at the next tool boundary and persist across goal-max phase turns; Shift+Tab also works while the Goals tab or a phase's question dialog is open. A change made during an active flow overrides that run's phase mode ceilings, including the read-only clarify, goal-decision and summary phases. A mode selected before the flow starts still respects those ceilings for that run. Managed settings restrictions still apply, and a refused permission update is shown as an error.

A goal with a check has a second line in the Goals tab: `check passed`,
`check failed (exit 1)`, `check not run` or `check not run yet`, then who set
it (`person` or `model`) and the command; enter shows the end of its output.
Pausing stops a check that is running; it runs again on resume.

The control words are commands only alone (`status`, `goals`, …) or, for
`add` and the rest, only while a run is active, so `/goal-max add rate
limiting to the API` with no run starts one with that intent. Esc during a
phase turn pauses the run without counting an attempt; `/goal-max resume`
or any message continues it. The run belongs to the session: `onlybash
attach` and the agent hub follow it (the hub row reads `goal-max ·
implement · goal 1/3`), and it survives a daemon restart.

`onlybash --goal-max "<intent>"` opens the TUI and starts the run at once,
as `/goal-max <intent>` would; `--goal-max-goals FILE` starts from that
goal list and `--skip-clarify` at decide goals. With
`ONLYBASH_DISABLE_GOAL_FLOW` set, `/goal-max <intent>` answers `goal-max is
disabled` and starts nothing (PRD-026).

## Reference captures

The terminal layout and key bindings draw on live Claude Code sessions. The working pulse and goal controls were compared in tmux against version 2.1.346. The CLI help inventory records the reference commands and options. [Terminal captures](../research/claude-code-agent-ux/screenshots/) · [CLI inventory](../research/claude-code-cli/)

## Layout

```
┌─┐┌┐┌┬  ┬ ┬╔╗ ┌─┐┌─┐┬ ┬   OnlyBash v0.1.0
│ ││││││  └┬┘╠╩╗├─┤└─┐├─┤  claude-sonnet-5-5
└─┘┘└┘┴─┘ ┴ ╚═╝┴ ┴└─┘┴ ┴   /home/user/project

❯ explain what this repository does

  Thought for 4s, read 1 file

● This repository implements an agent runtime. The entry point is
  cmd/onlybash/main.go, which wires the API, fabric and runtime together...

✻ Brewed for 18s · 12.4k tokens · $0.04



────────────────────────────────────────────────────────────────
❯ 
────────────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle) · ← 2 agents
```

## Elements

**Header block.** The block-letter ONLYBASH banner in the accent colour, the
dim tagline `── THE BASH-POWERED WORKSPACE ──` centred beneath it, then
`OnlyBash vX.Y.Z · model` and the folder, then a blank line (under 68
columns: the small box-drawing wordmark with the facts beside it). It is
shown once at the top of a session, never repeated.

**User prompt line.** `❯` in the accent colour followed by the submitted text.
The live input box reuses the same glyph.

**Status line above the answer.** Dim, indented two spaces: a verb in the past
tense, elapsed time, and what was done, with a verb per kind of tool call —
e.g. `Thought for 8s, listed 1 directory, ran 3 shell commands · 1 failed`.
A shell command whose first real step is `ls`, `find`, `tree` or `fd` counts
as listing a directory. With no tool calls the line is just `Thought for 8s`, and so it is when the row
right above it already counts all calls of the turn.

**Shell tool rows.** `● Bash(<command>)` clipped to the window with `…` (of a command with several lines the first one,
and what the model says it does: `● Bash(python3 - <<'PY' … · Add the edit tests)`), then
a `⎿` block with the command's real output: the first stdout line, up to 12
more (`… +N lines` past that), stderr in red; `(No output)` for silence and
`Error: Exit code N` for a failure.

**Consecutive tool calls fold into one row.** When a call follows another with
nothing between them (no text, prompt or agent row), as in Claude Code's
collapsed groups, they become `● Ran 3 shell commands · 1 failed (ctrl+o to
expand)` (the same verbs as the turn summary: read, listed, wrote, edited,
ran, used) with the latest call under it (`⎿  Bash(ls /nope)`). The row grows
in place as calls arrive. The [transcript view](#transcript-view) (`ctrl+o`)
shows every call with its output. A single call stays a normal row.

**Answers are drawn as Markdown.** This is so while an answer streams, in a
conversation you reopen, in an agent's view, for `/btw` and for the final
answer of `/goal-max`:

| In the answer | On the screen |
| --- | --- |
| `# Heading` | bold, the first level also underlined |
| `**bold**`, `*italic*`, `~~struck~~`, `` `code` `` | drawn so, without the marks |
| lists | `-` or the number; a long item goes on under its text |
| `> quote`, `---` | a dim bar at the side; a line |
| `[text](address)` | the text, then the address in brackets, so you see where it leads |
| a code block | its lines indented by two, every character as written; a tab is drawn as spaces to the next fourth column; a line that is too long goes on in the next row |
| a table | with a frame and aligned columns. Long cells wrap; where a column would be too narrow for its words, each row is a list of `Header: value` lines. With the mouse, [wide tables](#wide-tables) go sideways instead |

A half-written table shows its finished rows, and its columns only get wider.
A mark that opens `**bold**` or `` `code` `` is hidden before its end arrives.
Bold and the like must end on the line they start on; HTML and formulas stay as
they are. Escape sequences and control characters from the model are left out.

**Code is coloured** when the ` ``` ` names its language: comments dim, strings, numbers and
keywords in colours of the theme. OnlyBash knows Go, Python, JavaScript and TypeScript, JSON,
YAML, shell, Rust, SQL, HTML and XML, CSS, and with one common list of keywords C, C++, Java, C#,
Kotlin, Swift, Scala and Dart; in a `diff` block the added and removed lines have the
theme's colours for them. Without a language, or with another one, nothing is guessed. It is a small
scanner, not a parser: in rare places, such as a regular expression with a quote in it, a colour
is wrong, but never a character. `/diff` colours code by the end of the file's name. To turn it off, set
[`syntaxHighlightingDisabled`](#screen-settings).

**A path is a link** when it names a file of the project, in an answer and in the line of a call (`Read(src/main.go)`): it is underlined, and a click shows the
file [beside the conversation](#a-file-beside-the-conversation).

**`owner/repo#123` is a link** to that issue or pull request, on the host of the
folder's git remote `origin`:

| Remote on | Opens |
| --- | --- |
| github.com, a GitHub Enterprise | `https://HOST/owner/repo/issues/123` |
| gitlab.com | `https://gitlab.com/owner/repo/-/issues/123` |
| bitbucket.org, codeberg.org, gitea.com, a host without a dot (a name from `~/.ssh/config`) | no link |

A bare `#123`, a path of three parts such as `group/sub/project#123`, code, and a
reference that does not fit in one row stay text, and so does everything in an answer of
more than 1,000 lines or 100,000 characters. There are links in kitty, Ghostty, iTerm2,
WezTerm, Alacritty, Warp, Zed, VS Code, Windows Terminal and the terminals built on VTE,
such as GNOME's; inside tmux and in others only with `FORCE_HYPERLINK=1`, and with
`FORCE_HYPERLINK=0` in none. Git is asked once at the start, and only in a repository you
trust. A client of a server on another machine has no links.

The text itself does not change: `/copy`, `/export` and the
[transcript view](#transcript-view) (`Ctrl+O`) give the Markdown as the model
wrote it. With `NO_COLOR` it is drawn the same way without the colours. In a pipe,
with `-p` and with `--json` the answer stays as written, with the indentation of its
code, and [screen reader mode](#screen-reader-mode) reads it as plain text.
The drawing is in `internal/tui/markdown.go`, the colours of code in
`internal/tui/code_colours.go`.

**Errors.** A failure starts a block at column 0 with a red `✗ ` and is
wrapped with a two-space hanging indent. Short messages show whole; a long
one (over 10 wrapped rows, as in Claude Code) is cut at 10 rows and ends in
`…` on its own row and a dim `  (ctrl+o to expand)`: the
[transcript view](#transcript-view) has the whole message. The provider error
body bound is generous (8 kB) so expansion shows the real reason, not a
pre-cut one.

**Panels: empty, loading, failed.** The three never look alike. A panel says
`Loading…` (or what it waits for) until its first answer; it says it is empty,
and how to add something, only once it knows; and a failure says what went
wrong and what to do next, wrapped whole in red. A failed call never shows the
request line, a status number or a Go error chain. `errText`
(`internal/tui/error_text.go`) writes those sentences and `errorRows` draws
them in a panel:

| Failure | Text |
| --- | --- |
| no connection | `The OnlyBash daemon is not answering (connection refused). /restart-daemon starts it again.` In the hub: `In a shell, onlybash restart starts it again.` With `--server`: `The OnlyBash server at <url> …. Check that it runs.` |
| no answer in time | `… took too long to answer. Try again: /resume` |
| an answer that breaks off | `… stopped in the middle of its answer. Try again: /resume` |
| server error | `… failed: <its message>. Try again: /resume` |
| refused request | the server's own message |
| unknown route | `… is too old for this. …` |
| a settings file that is not valid | `The file <path> cannot be read: <why>. Correct it. onlybash config check shows where.` |
| a file it may not use | `Could not use <path> (permission denied). Check who may read and write it.` |

What did not happen comes first where it is not plain (`Your message was not
sent.`, `Not saved.`). The request, the status and the raw error are in the
debug log: `onlybash --debug`.

**Trying again and leaving.** A panel that could not be read ends in `ctrl+r to
try again · esc to close`: `ctrl+r` reads it again in place, and an answer that
comes after `esc` does not open it again. A command whose answer comes under it
(`/resume`, `/rewind`, `/schedule`, `/reload-skills`, `/restart-daemon`) says
above the prompt what it waits for once that takes 0.4 s, such as `Reading the
conversations… esc to cancel`. `/branch`, `/background`, `/goal-max` and
`/rewind undo` change something, so they say what they do but cannot be left
halfway.

| Panel | Empty | Loading | Failed |
| --- | --- | --- | --- |
| Hub | the three sections explained | `Loading sessions…` | the error, without the empty sections |
| Background | `Nothing is running. ctrl+b moves a running command here.`; a page: `No output yet`, `No output` once it ended | `Loading…` | the error on the list or page; polling goes on, and a stop that failed is an error row |
| `/model` | `No provider or model matches` | `Loading models from every provider…` | the error; a switch that failed keeps the list, so `enter` tries again |
| `/skills` | `No skills. Add .claude/commands/<name>.md …` | `Loading…` | the error |
| `/memory` | the two ONLYBASH.md files that can be made | read at once | the file or setting that cannot be read, with what could be; a missing editor is named |
| `/resume` | the picker with `No other conversations in this project. ctrl+a lists those of all projects.` | `Reading the conversations…`, also for the one chosen; in the picker `Searching messages… n of N` | the error under the command; in the picker `The search failed. …`, `ctrl+r` searches again |
| Agent view | the origin line alone | `Loading transcript…` | `Could not read this conversation. …`; it is read again by itself, `esc` leaves. A message or stop that failed is said in the view, and in the hub at its top |
| `/mcp` | `No MCP servers. Add one: …` | `Checking servers…`, `Connecting again…`, `Waiting for you to sign in in the browser…` | the error; a server's row reads `✘ name   failed · enter shows why`, its page the whole reason and the next step. A failed sign-in stays on the page |
| `/hooks` | `No hooks. They go under "hooks" in …` | `Loading…` | the error |
| `/plugin` | `No marketplaces yet. …`, `No plugins. /plugin install …` | `Reading…`, `Fetching …` | the error; no "No plugins" when the list could not be read |
| `/permissions` | `Add a new rule…` alone | read at once | names each settings file that cannot be read, since its rules are missing from the lists; warns of deny and ask rules that can never match |
| `/rewind` | `No prompts to rewind to. Send one first.` | a notice above the prompt: `Reading the prompts…`, `Comparing the files…`; the sheet: `Restoring…`, `Summarizing… esc to cancel` | the error under the command |
| `/diff` | `No changes.` | `Reading the changes…` | the error in the panel; why a comparison is not possible, such as no default branch |
| `/goal-max` (workflows) | `No goals yet · they are decided after clarify` | `Loading the goal list…` | `Could not read the goal list. …`; when the session's run cannot be looked up, that error and not `No goal-max on this session` |
| `/schedule` | `No schedules. Add one with …` | none, the answer follows the command | the error; `Not saved. …` after a `y` |

An event stream ending before a terminal task event is a disconnect, not a successful answer. The turn reconnects from the last event it rendered (a single `Reconnecting… (n/3)` row shows while it retries), so a dropped connection does not end a healthy turn; after three failed reconnects the error preserves any transport diagnostic and advises reattaching to check status: the task may still be running on the daemon. Partial answer text remains above the error. Attached session views also recover failed/cancelled task state when the terminal event is missing, so an old failure cannot leave a permanent working spinner or block later turns. Provider failures show their diagnostic even when no answer was generated; nested ChatGPT stream errors retain the quota/error code and message.

In a conversation on another computer (`onlybash attach box:demo`) the network may be away for longer. The turn goes on there, and the terminal waits for it without a limit: `box has not answered for 40s. The turn goes on there, and this terminal shows it when the connection is back. Esc stops waiting.` A prompt that got no answer is sent again until one comes, under the same key, so the host runs it once. Esc gives it up; it then says that the prompt may have arrived all the same, and stops the turn if it turns out to have started. The answer to a question is sent again in the same way, until the turn is stopped. A stream on which not even the sign of life of every 15 s arrives for a minute counts as cut.

**Compaction rows.** `✻ Compacting conversation…` and `✻ Conversation
compacted · N → M tokens of messages` are block openers like the turn summary: at column
0, never indented under a tool row. While `/compact` works, the working line says so with its time:
`✽ Compacting conversation… (24s)`.

**Todo list.** When the agent calls `todo_write`, the checklist is drawn above
the composer (below the working spinner) and updates in place with one row per item (no redundant `Todos (3/7)` label) — `■` completed (dim), `▸` in progress (accent, showing
the item's `activeForm`), `□` pending — with `… +N more` past six rows
(keeping the in-progress item in view). The turn summary line gains
`· 3/7 todos` when a list exists. The list is working memory, carried into
the next turn's system prompt and the session's `todo.json`, never part of
the transcript, so `todo_write` has no row there. With [agent teams](agents.md#agent-teams) on, the list shared
with the subagents stands here instead: `▸ 2. Test the parser (explorer-3f9a)`,
`□ 3. Release · waits for 1, 2`. It stays between turns until all is completed.

**Teammates.** With [agent teams](agents.md#agent-teams) on, an agent with a name
keeps its row when it is idle: `◯ ann  Idle · Test the parser`. More than three
idle ones share the row `◯ 2 idle agents`.

**Agent rows.** `● Agent(<description>)` is drawn from the session's
`subagent.*` events, so it changes in place: `⎿  Initializing…`, then the
child's last three tool calls (`+N more tool uses`), then
`⎿  Done (4 tool uses · 34.5k tokens · 1m 2s)`, `Error: …` or `Stopped`.

**Plugins.** `/plugin` opens a panel with five tabs, as in Claude Code; `Tab` or `←`/`→` switch between them.

- **Discover** lists what your marketplaces offer. Type to search, `Enter` fetches a plugin and shows what it would run on your machine. Once you have seen all of it you choose where to install it: for you, for everybody on this repository, or for you in this repository only.
- **Installed**: `Space` switches a plugin on or off, `Enter` opens its details, where you can also update, configure or uninstall it. Plugins that are off are folded at the bottom.
- **Marketplaces**: add one (`owner/repo`, a git URL or a folder); `u` updates and `r` removes the selected one.
- **Errors** says what could not be loaded, and why.
- **Stats** (`/skill-doctor`) shows what each skill costs and how often it ran; `Enter` leads to where it is turned off. See [Finding unused skills](skills-and-mcp.md#finding-unused-skills).

`/plugin install NAME` goes straight to the review; a bare name is looked up in your marketplaces. `/plugin marketplace add|update|remove` do the same as the tab. A plugin with options asks for them one by one; sensitive ones show as dots, `esc` leaves the rest as it is.
`/reload-plugins` says what changed since the plugins were last read; an open conversation also looks with each prompt. See `docs/plugins.md`.

**Skills and MCP.** `/skills` opens Claude Code's skills panel in the prompt
box's place (`Skills` / `N skills` / `⌕ Search skills…`, then rows such as
`❯ ✔ hello   name-only · project · < 20 tokens`), and under them the file the
selected one comes from. The bundled skills are a closed group at the end (`→` opens it, `←` closes it). `↑/↓` move, `space` cycles a
skill on → `name-only` (the model sees the name, not the description) →
`user-only` (only `/<name>` runs it) → off (`◯`), `/` searches names and
descriptions, `t` sorts by tokens, `esc` closes and saves the changes to
`skillOverrides` in `.onlybash/settings.local.json` (`⎿  Updated 1 skill in
this project`, or `No changes`). `/mcp` lists the MCP
servers (`✔ connected · N tools`, with `· on-demand` for such a server, `✘ failed: …`, `needs approval · /mcp approve
NAME`, `approved · starts with its agent` for one of an [agent file](agents.md#servers-of-its-own)); `/mcp approve NAME` opens the page of a project server with what an approval lets run and the choice, `/mcp deny NAME` refuses it;
`/mcp reconnect|enable|disable NAME` (or `all`) acts on [any server](skills-and-mcp.md#reconnect-enable-disable). At
start-up a dim line such as `1 MCP server failed · /mcp` points at servers that
need attention, and `2 project hooks need approval · /hooks` at hooks waiting
for a decision; it never waits for one. MCP calls render as `● server - tool (MCP)(key: "value")` with
the first line of their result; skill loads as `● Skill(name)` /
`⎿  Successfully loaded skill`. The client sends its working directory as
`metadata.project_dir` with every task (see `docs/skills-and-mcp.md`).

**Questions.** When the agent calls `ask_user_question`, a dialog replaces
the prompt box, as Claude Code's AskUserQuestion: a tab bar (`Ask  Library ✔
 Features   Submit`, or `Ask · Name` for one question), the question, numbered
options with dim descriptions (`[ ]` / `[✔]` boxes when several may be
chosen, then `Next`), and a last row, `Type something else`, that takes the
user's own words (the `█` cursor shows on it as soon as it is selected; a pasted
text keeps its lines, and of a long one the last six rows show). `↑/↓`
move, `←/→` switch questions, `space` toggles, Enter picks; a number key picks
its numbered row — an option is selected as with Enter, while the free-text
row's number only moves the cursor there so typing starts (digits typed there
are text). Several questions end on a review tab (`Library:   React` …
`Submit answers` / `Cancel`). The transcript then shows `● Answered
OnlyBash's questions:` with `· question → answer` lines. `Esc` declines
(`● Declined to answer OnlyBash's questions:`) and ends the turn. Commands and other
calls that the agent had planned in the same reply after the question do not run: it
decides again when it has read your answer. The
spinner rests while the dialog is open.

`Run outside the sandbox` is the prompt for a command that leaves the command
sandbox: the command in full, `The agent says: …`, and `1. Yes, this once` /
`2. No`. Its row then reads `⎿  outside sandbox · …`, as does the shell list.

**Background shells.** As Claude Code: a Bash call the agent starts with
`run_in_background`, or one you move there with `Ctrl+B` while the turn waits
on it (the row shows `(ctrl+b to run in background)`; a passing `command
moved to the background` notice confirms), reads `⎿  Running in the
background (↓ to manage)` and keeps running after the turn. So does a command
that is still running at its timeout (two minutes unless the call names one;
sooner with `ONLYBASH_AUTO_BACKGROUND_TIMEOUT_MS`): the agent gets the output so
far and hears of the end. `ONLYBASH_DISABLE_BACKGROUND_TASKS=1` stops it instead.
The footer counts
them (`⏵⏵ auto mode on · 1 shell · … · ↓ to manage`) and the turn summary
ends `· 1 shell still running`. `↓` focuses the count: the input's cursor
hides and `1 shell` is drawn bold in reverse video, with `enter to view
tasks` after it. Enter then opens the Background dialog:
the list (`● command   running`, `Earlier in this session (N)`; `x` stops
one) or, for a single shell, its page (Status, Runtime, Command, the last ten
lines of Output in a box). A plugin's [monitor](plugins.md#monitors) is counted as
`1 monitor` and is not in the turn summary. When a shell ends the transcript shows `●
Background command "…" completed (exit code 0)` (or `● Task "…" was stopped
by the user`), and, if no turn is running, a turn starts so the agent can
react, with the notice in its prompt. The daemon starts that turn (PRD-065),
also with no terminal attached, and every terminal on the session shows it;
after ten such turns in a row without a prompt from you (settings
`backgroundWakeLimit`), or with `backgroundWake: false`, the line ends `· the
agent will hear of it with your next message` instead.

**Shell mode.** `!` on an empty prompt turns the prompt glyph into a magenta
`!` and the footer into `! for shell mode` (`Backspace` on the empty prompt or
`Esc` leaves it). Enter runs the line in the user's `$SHELL`, in the client's
working directory and with the user's own permissions — the user acting, not
the agent — echoes it as `! <command>` with a `⎿` block of stdout and red
stderr (30 lines, then `… +N lines`), then sends the command and its output
to the model as the next turn in `<bash-input>` / `<bash-stdout>` /
`<bash-stderr>` tags, at most 30,000 bytes of each. `Esc` or `Ctrl+C` stops a
running command, and the model hears nothing of it. A line pasted as `!cmd` runs
the same way. In a conversation on a [remote host](configuration.md#remote-hosts)
(`onlybash attach box:demo`) `!` runs nothing and says so: the shell would be this
computer's, not the host's.

What you type while the command runs waits for it, as in Claude Code: it is shown as
queued, the model reads the output first, and your messages go to that turn. `Ctrl+X`
`Ctrl+S` does not wait: it stops the command and all that it started, and sends your
messages with its output so far, marked as stopped.

A command that ends while a turn runs (a turn was running already, or a
background command woke the agent) joins that turn, which reads the output at its
next tool boundary, like a prompt that you type during a turn. Output that comes
too late for the turn starts the next one; after a turn that you stopped or that
failed it waits for your next prompt. In auto mode the command is your word, its
output is [not](configuration.md#auto-mode).

`Tab` completes what you typed from the earlier `!` lines of the project, newest
first; `Tab` again shows an older one that begins the same way. When the last
word has a slash (`./src/`, `~/`), a list shows the files and folders it can
become: `↑`/`↓` choose, `Tab` takes one and goes on into a folder, `Esc` closes
the list, and `Enter` runs the line as it stands. Names with spaces are escaped,
or left as they are inside quotes; hidden files show once you type their dot.
Use forward slashes on Windows too.

With `respondToBashCommands: false` in the settings a command starts no answer.
Its output is shown, and the model reads it with your next prompt, so you can
run several commands and ask about them together. `/clear`, switching to another
conversation or leaving OnlyBash puts what still waits into the conversation it
belongs to: the model reads it there when you go on with that one. If that does
not work, OnlyBash says so; output of a conversation in which nothing was said yet
is gone when you leave OnlyBash. When more than 400 KB wait, the output of the oldest commands is left
out, and the model is told so.

**Assistant message.** A filled accent bullet `●` at column 0, message text
wrapped to the terminal width with a two-space hanging indent. It grows as the
model writes.

**User messages.** Each message you send sits on a dark background band, as in
Claude Code: `❯` and the text, wrapped lines included, with every row padded
to the widest so the band is one rectangle. The lines stand as you wrote them, with
their indentation, the spaces inside them and the blank lines between them, also when
the conversation is resumed or copied; a line that does not fit goes on under where its
text starts. The band is grey 236 in dark
themes and 254 in light ones (black and white in the ANSI themes). Plain output
(`NO_COLOR`, `--plain`) has no band.

**Turn cost line.** Dim summary after the message, with the leading glyph cycling
through a set of playful verbs (`Brewed`, `Pondered`, `Noodled`, `Brewing`,
`Marinating`, `Simmering`, `Cogitating`) followed by elapsed time, token usage
and spend. Keep it quiet: one line, low contrast.

**Input frame.** Two full-width `─` rules bracketing the prompt line. The
upper rule separates history from input; the lower rule separates input from the
status footer. A prompt wider than the window wraps onto as many rows as it
needs (word-wrapped, continuation rows indented under the text) with the cursor
on the row and column it occupies; so does every line of a prompt of several
lines. A prompt taller than the window shows the part around the cursor.

**Footer.** Dim, one line:
`⏵⏵ auto mode on (shift+tab to cycle)` plus live facts — context usage, spend,
connected agents. shift+tab cycles Claude Code's permission modes: auto →
`⏸ manual mode on · ? for shortcuts` → `⏵⏵ accept edits on` → `⏸ plan mode
on` → `⏵⏵ bypass permissions on` (nothing asks, except what an ask rule names and
[removing the home folder or the disk](configuration.md#dangerous-removals); deny rules still refuse) →
auto. Bypass is left out of the cycle only when the settings set
`permissions.disableBypassPermissionsMode: "disable"`;
`--dangerously-skip-permissions` starts in it. `/permissions list` names the
cycle on its `Mode:` line. `onlybash chat --permission-mode <mode>` picks the
first one. A change reaches a running turn at its next tool call. Shift+Tab
also cycles the mode while a settings or Goals sheet is open. The mode is
stored with the session: a restart, an update or a crash of the daemon keeps
it, and a change made in another terminal shows here too.

**Permission prompt.** In the prompt box's place, as Claude Code's:
`Bash command` / the command / `Do you want to proceed?` / `1. Yes`,
``2. Yes, and don't ask again for `touch` commands this session``,
`3. No, and tell OnlyBash what to do differently (esc)`. The command stands there
with all its spaces. Of a long one you see a part and `Lines 1 to 20 of 84`:
`PgDn` and `PgUp` show the rest. `Tab` on `Yes` or
`No` opens a comment field on that row: Enter sends the answer with the
comment, Tab or Shift+Tab closes the field (your text stays for the next Tab,
but a closed field sends nothing), and Esc still declines. No other key answers
while it is open. With `Yes` the action runs and the agent reads the comment
with the result; with `No` the comment is the reason and the agent goes on
without a new prompt. The conversation shows it as `You said: …` under the call.
The rows that save a rule or allow something for the session take no comment.
All of this works for subagents and for sessions on other machines; where the
session's daemon is older and cannot pass a comment on, Tab says so.
Esc, or "No" without a comment, stops the turn: the call's row reads
`⎿ Interrupted · What should OnlyBash do instead?`. Where a rule can be saved
([when](configuration.md#permissions)),
`Yes, and don't ask again in this project` comes before "No", with the rule and its
file on the next line; afterwards the transcript says that it was saved, or why
not. In manual and accept edits mode the question about a command also has
`Yes, and switch to auto mode`, right before "No": the command runs, and the
session goes on in [auto mode](configuration.md#auto-mode). It is missing where
auto mode is disabled or a goal-max phase does not allow it, where one of your `ask` rules or a hook
wants the question (auto mode would ask too), and in the question of a subagent, which has a mode of its own. A [dangerous removal](configuration.md#dangerous-removals) has the title
`Dangerous removal`, says why it is asked and offers only `Yes, this once` and
`No`. Plan approval (`exit_plan_mode`) uses the same box, titled
`Plan`, and switches the footer to accept edits or manual. The agent can turn plan mode on by
itself before a larger change; when it did so in auto mode, the first answer goes back there.

`Ctrl+G` at that question opens the plan in `$VISUAL` or `$EDITOR`. What you save
takes the plan's place in the box, so you see it again before you answer, and that
version is what you approve; the agent gets it with your answer, also when you ask
for changes. Saving nothing new, or an empty file, leaves the plan as it was. A plan
longer than the box pages with `PgUp`/`PgDn`; from 110 columns it is
[beside the conversation](#the-plan-beside-the-conversation). With `showClearContextOnPlanAccept: true`
in the settings the first answer is `Yes, clear context (42% used) and auto-accept edits`:
it approves the plan and carries it out in a new conversation that starts with nothing
but the plan, in the permission mode the answer names. The conversation before is
kept, as after `/clear`, and `/resume` goes back to it. It is not offered while a
`/goal` or `/goal-max` is on, which belong to their conversation.

The first ctrl+c on an idle prompt replaces it with
`ctrl+c again to exit` for two seconds; a second ctrl+c in that time exits.
As in Claude Code, if the idle prompt holds text, that first ctrl+c also
clears it (pasted rows too), and `↑` brings the text back from history.
While a turn runs, ctrl+c stops it exactly as Esc does: the task is cancelled on
the daemon, so a reattach shows it stopped rather than still at work. In an
attached session (`onlybash attach`, or `-c`/`--resume` on a background session)
ctrl+c detaches instead: the first shows `ctrl+c again to detach (the
session keeps running) · esc to interrupt`, the second returns to the shell and
the turn keeps running in the daemon. Esc still stops it.

A permission prompt or question never takes what you are typing. While the
prompt line has text in it (typed, pasted or recalled), the prompt is shown
above your draft without a selected row, and every key goes on into the draft.
Its last line says how to answer: `Send, clear or stash your draft (ctrl+s) to
answer`. Enter sends the draft as at any time, which queues it while a turn
runs; Ctrl+C clears it without stopping the turn (↑ brings it back); Ctrl+S
stashes it. Esc on a draft still stops the turn, which closes its prompt, and
the draft stays.

You can also begin to write while a question is open. The first letter, or a
paste, starts a draft below the question, and Enter sends that draft: it is no
answer, however long you stopped to think. The next Enter is. On the free-text
row and in the comment field text stays where it is. A digit alone picks its row,
so paste a text that starts with a digit, or put a letter first. What the prompt line would not show (a space at the start, letters in vim's
NORMAL mode) is dropped; then the hint is `Enter once more to answer`, and the first
Enter does nothing.

For the first 0.7 seconds that a prompt takes keys, only Esc
counts, and `Tab`, which opens the comment field and keeps what you type there,
so a key already on its way answers nothing. Pasted text never picks a row. All of this
holds for subagents' and goals' questions too. Where a panel asks or approves (the
cost of another model, hooks, MCP servers, a plugin before it is installed), text
does nothing, and the first Enter after it does nothing either.

It is the same while anything else has the keys: a panel (`/usage`, `/export`,
`/permissions` and all others), a picker, a menu, a search, the agents hub or
the agent list. It stays as it is and says `A question is waiting · close this
to answer`. The question comes when it is closed, and then not even Esc counts
for the first 0.7 seconds. The keys that scroll the conversation work while a
question is open.

### The plan beside the conversation

When the agent presents a plan, a window of 110 columns or more shows it to the right of the
conversation, and the question on the left keeps only its answers. In a narrower window the plan
stays in the question, and `→` opens it on the whole screen.

| Key | Does |
| --- | --- |
| `→` (at the question, or in the empty prompt) | go to the plan's lines |
| `↑` `↓` `PgUp` `PgDn` `Home` `End`, a click | choose a line |
| any text, or `Enter` | write a comment on that line; `Enter` keeps it, `Esc` drops it, an empty one is removed |
| `Ctrl+G` | change the plan in your editor; comments stay with their lines |
| `Tab` | on to the answers |
| `Esc` | back to the question; without one, close the plan |
| `Ctrl+↑` `Ctrl+↓`, the wheel | scroll the plan while you are at the question or in the prompt |

All comments go to the agent as one answer, each with the number and the text of its line. Once there
are any, the question stands on `No, keep planning`: `Enter` there sends them and the agent presents a
new plan. With a `Yes` they go along, and the agent follows them while it carries the plan out.

A plan that was made without plan mode is carried out in the permission mode that is on
(`Yes, and carry it out`); the second answer has each edit ask first or, where that is so already, accepts
edits.

`/plan open` opens the last plan the same way, with the comments you had not sent, also in a conversation that you
opened again (there without them, and only when the plan is among the messages that were loaded). It changes neither
the permission mode nor anything else. From there `Tab`, or `Enter` in the empty prompt, asks how to go
on: carry the plan out, or send your comments and changes. The first answer keeps the permission mode
that is on; every other mode is an answer of its own that names it. In plan mode, which cannot carry
anything out, you choose between accepting edits and approving each one. While a turn runs the plan can be read
and commented on, and goes on after it.

### Wide tables

A table of three columns or more keeps its width when the window would leave a cell fewer than 12
columns. Its first column stays, and `Shift` and the wheel, or the wheel sideways, moves the others;
a `‹` or a `›` at the edge says that there is more on that side:

```
  │ City   │‹to none │ third in line │ fourth estate │ fift›
```

Each table moves on its own. A column is then at most 40 columns wide and wraps longer text; the first
one takes at most a third of the window. Marking and copying take whole cells, also what is not on
the screen. Everything else wraps as before: code, `Ctrl+O`, `/export`, `-p`, a
[screen reader](#screen-reader-mode), a window under 38 columns, `ONLYBASH_DISABLE_MOUSE=1`, and all
tables with `ONLYBASH_HORIZONTAL_SCROLL=0`. Some terminals keep `Shift` and the wheel for themselves.

## Colour

| Role | Colour |
| --- | --- |
| Accent / brand / `●` / `❯` | bright magenta-pink (`#D77757`-adjacent warm is fine; pick one and keep it) |
| Body text | default foreground |
| Dim meta, timestamps, footer | down-muted grey |
| Success | green |
| Warning / approval | yellow |
| Error | red |
| Tool / thinking | cyan |

Setting `NO_COLOR=1` keeps the interactive composer, menus and keyboard controls on a terminal. The cursor of the prompt stays in reverse video. Use 256-colour-safe values and honour non-TTY output (plain text
fallback, no box drawing).

### Themes

`dark`, `light`, their `-daltonized`, `-contrast` and `-ansi` forms, and:

- `auto` takes `dark` or `light` as your terminal's background is. OnlyBash asks the terminal at the start, on `/theme auto` and
  whenever the window gets the focus. A terminal that does not answer counts as dark.
- `custom:NAME` is a file `NAME.json` in `~/.onlybash/themes` or in Claude Code's `~/.claude/themes`:

```json
{"name": "Dracula", "base": "dark", "overrides": {"claude": "#bd93f9", "error": "#ff5555", "success": "#50fa7b"}}
```

A colour is `#rrggbb`, `#rgb`, `rgb(r,g,b)`, `ansi256(n)` or `ansi:name`, such as `ansi:cyanBright`. These of Claude Code's tokens
have a colour here: `claude`, `inactive`, `suggestion`, `permission` (goals and questions), `success`, `warning`, `error`, `userMessageBackground`,
`inverseText`, `promptBorder`, `planMode`, `autoAccept`, `bashBorder` (the prompt's lines while you type a `!` command), `diffAdded` and `diffRemoved` (behind the
lines of `/diff`). Others are ignored. A changed file counts within two seconds.

`/theme` without a name opens the list: `↑`/`↓` show the marked theme at once, `Enter` keeps it, `Esc` goes back to the one before,
and `Ctrl+T` switches the colours of code (`syntaxHighlightingDisabled`). The last row, **New custom theme…**, asks for a name and starts from the theme in use;
`Ctrl+E` on a theme of yours changes it. `Enter` on a colour lets you type it and draws the whole screen with it at once, `Backspace` removes it, and `←`/`→` on
`base` choose the theme it starts from. Each change is saved to `~/.onlybash/themes`. A theme from Claude Code's folder is changed in a copy there, and one of a plugin not at all. In plain and [screen reader](#screen-reader-mode) mode it is a list to read.

### Tips of your own

```json
{"spinnerTipsOverride": {
  "label": "Acme tip",
  "tips": [
    "Run /review before you open a pull request",
    {"id": "gateway", "text": "5xx errors? Look at the status page first", "cooldownSessions": 5, "priority": 2}
  ],
  "tipsFile": "~/acme/tips.json",
  "excludeDefault": false
}}
```

They take turns with the built-in tips, or stand alone with `excludeDefault: true`. The tip that was not shown for the
longest time comes next, and of two alike the one with the higher `priority` (-10 to 10). After a tip with an `id` was
shown, it stays away until OnlyBash was started `cooldownSessions` times more. `tipsFile` is an absolute path, or one from `~/`, of a JSON file
of up to 256 KB with a list of such tips, or an object with a list `tips`. It is read at the start. A tip is one line of
up to 500 characters; there are 200 at most, and an entry that is no tip is left out. When none can be used, the built-in
ones stay.

Tips of all settings files are shown. A project's file can only add plain texts, and they have the label `Tip`.

### Links in the footer

```json
{"footerLinksRegexes": [
  {"type": "regex", "pattern": "\\b(?<key>PROJ-\\d+)\\b", "url": "https://issues.example.com/browse/{key}", "label": "{key}"}
]}
```

When `PROJ-12` appears in an answer or in the lines that the screen shows of a tool's result, a link `PROJ-12` stands under
the footer: the five newest, as far as they fit. `{key}` stands for the group of that name; without a `label` the text that
matched is shown. In tmux, and in a terminal that is not known to show links, the address is written behind the name
(`FORCE_HYPERLINK=1` makes a link of it all the same).

The patterns are [Go's](https://pkg.go.dev/regexp/syntax): no lookahead and no backreference, and none can make the screen
hang. An entry that cannot be used is named at the start. The text can come from a file or a web page that others wrote, so
it is escaped and only fills its place in the address: it cannot lead to another host or up with `..`. The address must
begin with `https://` or `http://`.

### Compaction while you are away

With the one-hour prompt cache (`promptCacheTTL: "1h"`), a conversation of 200,000 tokens or more that you leave alone is
compacted about 54 minutes after the last answer. The provider still has it in its cache then, so the summary costs little,
and your next message sends the summary instead of the whole conversation. A line in the conversation says so. This needs
automatic compaction, and OnlyBash open and the computer awake until then; a question, an open menu or a queued message puts it off.

When you open a conversation of that size again, with `--resume`, `--continue` or `/resume`, and its last answer is more
than an hour old, the provider has none of it in its cache, whichever lifetime is set. A menu then offers to
**resume from a summary**. That reads the conversation once, and each message after it costs less; what the summary leaves
out the model no longer knows. **Resume all of it**, Esc or writing your message at once keeps everything.

`idleCompaction: false` turns both off, and `ONLYBASH_IDLE_COMPACT_MIN_TOKENS` is another size, from 100000.

### Screen settings

These have Claude Code's names and may stand in any settings file. They count from the next start.

| Setting | What it does |
| --- | --- |
| `spinnerVerbs` | `{"mode": "append", "verbs": ["Pondering"]}`: words for the working line, beside the built-in ones or, with `replace`, instead of them |
| `spinnerTipsEnabled` | `false`: no tips under the working line; notices such as a wait for a rate limit stay |
| `spinnerTipsOverride` | [tips of your own](#tips-of-your-own) under the working line |
| `footerLinksRegexes` | [links in the footer](#links-in-the-footer) for IDs such as `PROJ-12`; your own and the managed settings only |
| `externalEditorContext` | `true`: `Ctrl+G` opens the editor with the agent's last answer above your prompt, as lines that begin with `#`, at most its last 50. Only what is below the marker line becomes your prompt. Your own and the managed settings only |
| `idleCompaction` | `false`: a long conversation that you leave alone is not [compacted while idle](#compaction-while-you-are-away), and no summary is offered when you open it again; a project's file can only turn it off |
| `showTurnDuration` | `false`: no line with the time, tokens and cost after an answer. The tokens there are those of the turn that were neither read from the prompt cache nor written to it; the cost has those too. Subagents are in neither: `/usage` has them |
| `timeFormat` | when a turn was `done`, times in the [transcript view](#transcript-view) and of the next [reminder](#repeating-a-prompt): `12-hour`, `24-hour`, `24-hour-utc` or a strftime pattern such as `%Y-%m-%d %H:%M`; without it, 24 hours |
| `timeZone` | the zone of those times, such as `Europe/Dublin` |
| `terminalProgressBarEnabled` | `false`: does not tell ConEmu, Ghostty 1.2 or iTerm2 3.6.6 (and later) that a turn is running; not told in tmux |
| `terminalTitleFromRename` | `false`: a name that you give does not change the [title of the terminal](#titles) |
| `emojiCompletionEnabled` | `false`: `:heart:` in the prompt stays as it is, see [Emoji](#emoji) |
| `promptSuggestionEnabled` | `true`: suggests a [next prompt](#suggested-next-prompt) after an answer |
| `awaySummaryEnabled` | `false`: no [recap](#recap) when you come back |
| `autoContinueAtUsageLimit` | `false`: a turn that a rate limit stopped does [not go on by itself](#when-a-rate-limit-stops-the-turn) |
| `syntaxHighlightingDisabled` | `true` draws code in answers and in [`/diff`](#the-changes-diff) without the colours of its language; added and removed lines keep theirs. `ONLYBASH_SYNTAX_HIGHLIGHT=false` in the environment does so in `/diff` only |
| `respondToBashCommands` | `false`: a `!` command starts no answer; the model reads its output with your next prompt, see [Shell mode](#elements) |
| `defaultShell` | `bash` or `powershell`: what runs your `!` commands. Where that one is not installed the other does. Unset it is `$SHELL`, on Windows the Bash of Git, else PowerShell. The model's own commands always run in Bash; a repository's file does not count |
| `showClearContextOnPlanAccept` | `true`: a first answer to a [plan](#elements) carries it out in a new conversation |
| `viewMode` | the view a conversation starts in: `default`, `verbose` (the tool calls are unfolded) or `focus`, see [The focus view](#the-focus-view). It goes before `verbose` and the last `/focus`; `--verbose` goes before it, once |
| `verbose` | `true`: tool calls are shown one by one with their output, as if unfolded; long output is still cut, `Ctrl+O` has all of it |
| `autoScrollEnabled` | `false`: the view stays where it is while output arrives, also after you sent a prompt or scrolled to the end. The last row counts what is below, and `Ctrl+End` goes there. Permission prompts and questions still appear below |
| `wheelScrollAccelerationEnabled` | `false`: every notch of the mouse wheel moves as far, however fast it is turned, see [Scroll speed](#scroll-speed) |
| `maxProseWidth` | a whole number from 40: the text of answers (paragraphs, headings, lists, quotes) wraps there in a wider window; tables and code use all of it. Other values are ignored |
| `askUserQuestionTimeout` | `60s`, `5m` or `10m`: how long the model's questions wait, see [Questions that nobody answers](#questions-that-nobody-answers) |

### Spelling

`"spellcheck": {"enabled": true}` in your settings underlines words of the prompt that
[aspell](https://github.com/GNUAspell/aspell), [hunspell](https://github.com/hunspell/hunspell) or
ispell does not know, shortly after you typed them. OnlyBash uses the first of the three that is
installed, and brings none. The other keys, all optional:

| Key | |
| --- | --- |
| `checker` | `aspell`, `hunspell`, `ispell` or `auto` |
| `language` | the name of a dictionary, such as `en_GB`; else the checker's own. Anything that is not a plain name is ignored |
| `color` | `yellow` and the other seven names, `#rrggbb`, `rgb(r,g,b)`, `ansi256(n)` or `ansi:<name>`; else the theme's red |

The word you are typing is left alone. So are commands, `@` mentions, addresses, paths, flags, words with
digits or a capital letter inside, text in backticks, and scripts that write no spaces between words.
Nothing is checked in shell mode, in a search or in screen reader mode. To have a word accepted, add it to the
checker's personal dictionary. When the checker is missing, fails twice in a row or takes longer than
15 seconds three times, the line above the prompt says so and checking ends until the next start.
The key counts in your settings, in `--settings` and in the managed settings, the highest of them as a whole, and not in a project's.

### The focus view

`/focus` leaves only your last prompt, one line for the tool calls since, with the
lines they added and removed, such as `● Edited 2 files, ran 1 shell command +12 -3`,
and the answer. Errors, notes and what commands reply stay, too. `/focus` again shows
everything, and `Ctrl+O` does at any time; nothing is lost. It works while a turn runs,
and the next conversation starts as you left it, unless `viewMode` is set.

Once a turn is over the lines are counted in the files themselves, so what shell commands
change counts too. While it runs, and where there are no [file snapshots](configuration.md#file-snapshots),
they come from what the agent passed to its edit and write tools: a file that is written anew
then counts whole.
Screen reader mode has no focus view, as it prints each line once.

### Titles

The tab or window of the terminal shows the title of the conversation, with a sign before it: `●` OnlyBash works, `?` it waits
for your answer, `✓` it is done. Without a title it says `onlybash`. When you leave, terminals that can keep a title show the
old one again.

A conversation gets its title after the first prompt that you type. `/resume`, `onlybash --resume` and the agents hub show it
too, and `onlybash --resume "Login button bug"` opens it. A name that you give with `/rename`, `Ctrl+R` or `--name` replaces it
and is never replaced itself.

**When a request is sent for it.** Only for a conversation with a Claude model whose provider lists a Claude Haiku that your
settings allow: one short request to that Haiku, with the first 2,000 characters of the prompt. It goes to the provider of the
conversation and to no other. Its cost is in `/usage`. With any other model, a local one too, the title is the first six words
of the prompt, and nothing is sent. They are also the title when the request fails.

- `ONLYBASH_TITLE_MODEL=ID` names another model of the conversation's provider, also for models that are no Claude.
  `ONLYBASH_TITLE_MODEL=none` never sends a request. The daemon reads it: set it in `env` of your own `settings.json`, or
  restart the daemon.
- `ONLYBASH_DISABLE_TERMINAL_TITLE=1` (or `CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1`) leaves the terminal's title alone. New
  conversations get no title then, and no request is sent.

`onlybash -p` makes no title.

## Interaction

| Key | Action |
| --- | --- |
| `Enter` | Submit input. A command typed in full runs at once, also with the slash menu open and when it could take an argument: `/compact` Enter. On a part of a name Enter runs the marked command: `/expo` Enter runs `/export`. `Tab` fills in `/<command> ` instead, for arguments. In front of other text, or in the middle of a prompt, Enter only completes the name. What is looked up and replaced is what stands between the `/` and the cursor: the text behind the cursor stays, one space away, so `/con` typed in front of `explore this machine` becomes `/config explore this machine`. |
| Typing during the start | What you type while OnlyBash starts is in the prompt when it is there. Enter behind one line sends it, as if you had typed it later: a line that begins with `!` runs as a shell command, and one that begins with `/` runs as a command (on a part of a name, the marked one). Several lines stay a draft until you press Enter: they could be a paste, and nothing of one is sent line by line. An Enter from the start never answers a question: when one is open, the line stays a draft. A dialog that comes first, such as the one about the folder, drops what was typed before it. |
| `Shift+Tab` | The next permission mode: auto → manual → accept edits → plan → bypass permissions → auto (see "Footer" above). |
| `Ctrl+C` | Interrupt the running turn (a draft in the prompt is kept); on an idle prompt, clear the text (`↑` restores it); press again to exit. |
| Paste | As in Claude Code 2.1.353, a paste stays in the prompt and nothing is sent until Enter. Short text (up to 2 line breaks and 800 characters) goes in at the cursor as typed, with `❯` on the first row and later rows indented. Its indentation and its blank lines stay, on the screen and in what is sent (in the row you edit a tab becomes four spaces); only the blank lines before and after the whole prompt go. Longer text becomes one `[Pasted text #N +K lines]` token (`[Pasted text #N]` for a single long line; `N` counts up for the session, `K` counts line breaks), and the footer says `paste again to expand`. Pasting the same text again swaps the token for the text, unless it is larger than 256 KB. The token acts as one character: Backspace just after it deletes it, and `←`/`→` step over it. Enter sends the pasted text in the token's place. A dropped file is a paste of its path: a picture then opens from anywhere; a path inside other pasted text does not have that effect. In a conversation on another computer the dropped file shows as `[File plan.pdf → box]` and [goes there](configuration.md#pictures-and-files-for-a-conversation-on-a-host) on Enter. `↑` history recalls the prompt with the token. A newline inside an unbracketed burst of keys is still taken as Enter. |
| `Ctrl+V` | Paste a picture from the clipboard, as in Claude Code (on Windows and WSL also `Alt+V`, for terminals that keep `Ctrl+V`). It shows as `[Image #N]` at the cursor, acts as one character, and is sent with the prompt if the token is still there on Enter. A clipboard that has plain text pastes the text, as before. Needs `wl-clipboard` (Wayland) or `xclip` (X11) on Linux and nothing on macOS (`pngpaste` is used when installed), Windows and WSL; a missing tool is named with the command that installs it. Over SSH the clipboard is on the other computer: copy the file over and paste its path. For a conversation on [another computer](configuration.md#pictures-and-files-for-a-conversation-on-a-host) the picture goes there with the prompt, as does a file dropped on the terminal. Not in shell mode or in a subagent's view; while a turn runs, the prompt waits for its end. [Limits](guides/questions-answered.md#how-do-i-show-the-agent-a-picture). |
| Invisible characters | As in Claude Code, Enter removes characters that a terminal draws as nothing (tag characters, bidirectional controls, zero-width spaces, control characters) from the prompt and from the pastes in it, so what you send is what you saw. It says `Removed 3 invisible characters from your prompt`, and history keeps the cleaned text. A command or `!` line is not run at once: it goes back into the prompt with `Removed 3 invisible characters · review · enter to send`, and a second Enter runs it. The joiners of Persian and Indic scripts, emoji sequences and the variants of Chinese characters stay. The same holds for the agents hub's task and reply lines and for `onlybash "prompt"`. `-p`, `--bg` and a piped prompt are sent as given: a script says exactly what it means. |
| Prompt of several lines | Edited as in Claude Code 2.1.353. `Ctrl+J` breaks the line at the cursor, and so do `Alt+Enter`, [`Shift+Enter`](#shiftenter) and Enter after a `\`. Backspace at the start of a line joins it to the line above, and Delete at its end joins the line below. `←` at a line's start goes to the end of the line above, and `→` at its end goes to the start of the next. `↑`/`↓` move between lines and keep the column; `↑` on the first line recalls history, and `↓` comes back to the whole draft. Home/End go to the start or end of the current line. Enter sends every line. |
| `Ctrl+D` | On an empty prompt: `ctrl+d again to exit`; a second one within 800 ms [leaves](#leaving-a-conversation). With text in the prompt it deletes the character after the cursor. |
| `Ctrl+Z` | Suspend OnlyBash; `fg` brings it back ([more](#slow-lines-and-odd-terminals)). |
| `Ctrl+L` | Draw the screen again, when something garbled it; the conversation and your input stay. |
| `Esc` | Close the slash menu or help; interrupt the running turn (the task is cancelled on the daemon too, so every terminal sees it stopped; the answer so far and what a stopped command had printed stay, on the screen and for the model, and after reopening the conversation shows where it was stopped); while viewing a live agent, stop it (otherwise return to main). |
| `↑` / `↓` | Input history, as Claude Code's: `↑` shows what you typed before in this project (prompts, slash commands, `!` lines; this and earlier sessions, newest first, from `~/.onlybash/history.jsonl`), `↓` steps forward and back to your draft. With queued input `↑` takes back the messages that the turn has not read, ahead of your draft, and records them in the history. A queued command comes back alone, into an empty prompt, and what waits before it stays: joined with a message it would take that as its arguments. Navigate the slash menu while it is open. With no history, `↑` scrolls; the wheel and PgUp/PgDn always do. |
| Mouse wheel, `PgUp` / `PgDn`, `Ctrl+Home` / `Ctrl+End` | Scroll the conversation: [3 lines a notch](#scroll-speed), half a screen, to the start, to the end. `Ctrl+PgUp` / `Ctrl+PgDn` go a whole screen and `Ctrl+Shift+↑` / `Ctrl+Shift+↓` a line. All of them can be bound (`scroll:*`). The TUI owns the screen, so the terminal's own scrollback does not move it. Scrolling stops at the first line and at the bottom; while scrolled up, output arriving below does not move the lines on screen. Then the first row names the newest prompt above the view, and the last one says how many lines are below, or `3 new messages` when something came since; a click on either goes there. What you send (a prompt, a command, a `!` line) goes to the end again. |
| Drag with the mouse | Marks text in the conversation and, when you let go, copies it ([Select and copy](#select-and-copy)). |
| `↓` (empty prompt) | Focus the agent panel. There: `↑`/`↓` select, `Enter` views, `x` stops a live agent, with the agents and commands it started, or dismisses a finished row, `Esc` returns to the prompt. |
| `←` (empty prompt) | Open the agent hub (sessions grouped Needs input / Working / Completed). Every session in this directory is listed — including named ones (`ctrl+r`, `--name`, `onlybash attach <name>`) and background ones whose turn ran elsewhere — so any conversation can be [opened from the hub](#opening-another-session). There, as in Claude Code: `ctrl+r` renames the selected session in place (enter to save, esc to cancel; stored as the session's `title`), `space` opens a reply box under the list (the session's latest line, `waiting 2s`, `❯ reply`; enter sends the reply as that session's next turn without leaving the hub, space or esc closes it; while it is open the cursor is only in the reply box, not in the hub's own input bar), `ctrl+x` stops a running session and arms `ctrl+x again to remove`; the second `ctrl+x` deletes the session on the daemon (`DELETE /v1/sessions/{id}`: tasks, events, subagents, folder), whatever its state, so it is gone after a restart too; enter opens. |
| `Ctrl+F` | Search the conversation: type to filter case-insensitively, `enter` jumps to the first match from the top of the screen, `n`/`N` (or `ctrl+n`/`ctrl+p`) walk the matches, `esc` closes and restores the view. See [Searching the transcript](#searching-the-transcript). |
| `Ctrl+O` | Open and close the [transcript view](#transcript-view). |
| `Ctrl+X A` | View the most recently spawned subagent. |
| `Ctrl+X F` | Open the last file whose path is on the screen [beside the conversation](#a-file-beside-the-conversation); again, the one before it. |
| `Ctrl+T` | Hide or show the agent's task list above the prompt. It shows by itself while a turn runs, and a list shared with subagents also between turns while something in it is left. |
| `Alt+P` | Open the model picker (`/model`); your draft stays. |
| `Alt+T` | Turn the model's thinking off or on for this session. **Thinking mode** in `/config` keeps it for all of them ([Without thinking](configuration.md#without-thinking)). A model that cannot do without it says `Thinking can't be turned off for this model`: Claude from 5.5 on and Fable, and models of another provider without [`reasoning.off`](configuration.md#reasoning). |
| `Shift+↑` / `Shift+↓`, or `Ctrl+X` then `=` / `-` | The next higher or lower effort level that the model takes, for this session. `/effort` keeps one for later sessions too. |
| `Ctrl+G`, `Ctrl+X Ctrl+E` | Edit the prompt in `$VISUAL` or `$EDITOR`; `Ctrl+G` at the question about a plan edits the plan. |
| `Ctrl+_` | Take back the last edit of the prompt, a typed word at a time. |
| `Ctrl+K`, `Ctrl+U`, `Ctrl+W`, `Alt+D`; `Ctrl+Y`, `Alt+Y` | Delete to the end or the start of the line, the text back to a space, the word ahead (letters and digits). `Ctrl+Y` puts the deleted text back at the cursor; `Alt+Y` right after it changes it for what was deleted before. |
| `Esc Esc` | Within a second, with nothing running: clear the draft (`↑` brings it back; not with vim keys), or on an empty prompt open the list of `/rewind`. |
| `Ctrl+X Ctrl+K` | Stop all live agents. |
| `Tab` | Complete the highlighted slash command or accept the highlighted `@` mention (inserting `@token `). |
| `Tab` in a permission prompt | On `Yes` or `No`: open or close the comment field (see "Permission prompt"). |
| `/` | Open the slash-command menu (filters as you type). A `/` that opens a word anywhere in the prompt completes a command under the caret, as Claude Code: `/goal /st` picks `/status`, `hi /st` picks `/status` and keeps `hi `; a slash inside a path or URL never opens it. A row is marked when the letters start a command's name or alias, or a word in it; `:`, `_` and `-` may be left out (`/adddir`, `/dir` and `/new` mark `/add-dir`, `/add-dir` and `/clear`). `Tab` takes it into the prompt, replacing only the `/token`; Enter runs it. After a typo the closest names are listed and none is marked: `Tab` or the arrows take one. When no row is marked, Enter submits: a name nobody knows answers `Unknown command: /name`, with the closest one, and starts no turn. |
| `@` | Open the mention picker: agents (by name/id), git repositories (the workspace's repository, repositories nested in the workspace, and each `--add-dir` working directory's repository, matched by name), MCP servers from `/v1/mcp` (connected/failed/needs approval, by name, with tool count), their [resources](skills-and-mcp.md#resources-and-prompts) as `@server:uri`, and workspace files and folders by path (every file `git ls-files -co --exclude-standard` lists in a git work tree, else a walk that honours `.gitignore`; up to `ONLYBASH_MENTION_MAX_FILES`, default 100,000), matched fuzzily so `@app.go` finds `internal/tui/app.go` (base-name matches, word starts and runs rank first; at most 50 file rows). Works after a command too — `/goal @repo`, `/compact @main.go` — and inside a sentence; nothing opens inside an email (`a@b`). Type to filter, `↑`/`↓` select, `Enter` or `Tab` inserts `@token ` with a trailing space, in front of what stands behind the cursor. When nothing matches, `Enter` sends the prompt. A file goes along with the prompt: see [Files in a prompt](#files-in-a-prompt). Repositories with the same name are shown disambiguated (`@one/same`, `@two/same`). |
| `Ctrl+B` | While a foreground Bash call runs: move it to the background (`ctrl+b twice` inside tmux, whose prefix it is). |
| `↓` (empty prompt, shells running) | Focus the footer's `N shells` count; Enter opens the Background dialog. |
| `!` (empty prompt) | Shell mode: Enter runs the line in your shell and shares the output with the model; `Tab` completes earlier lines and paths. |
| `/<skill> [$ARGUMENTS]` | Run a skill; every user-invocable skill is in the `/` menu (`(project)` / `(user)` after its description). A space after the name closes the menu, so Enter submits; behind `/effort` it opens the list of its levels. Once a command name or skill is complete and a space is typed, its argument hint shows dim after the prompt — a skill's `argument-hint` frontmatter (`/deploy  [env]`) or a builtin's syntax (`/goal  [<condition> | clear]`, `/effort  [low|medium|high|xhigh|max|auto]`) — and disappears as soon as an argument is typed. |
| `?` | Toggle the shortcut guide below the composer. A low window shows its first rows; `/help` has all of them. Typing closes it and keeps the text as your draft. |

### Transcript view

`Ctrl+O` shows the conversation in full: each command and its whole output, the
arguments of other tools, what the model thought where the provider sends it (for Claude see
[showThinkingSummaries](configuration.md#what-claude-thinks)), and for each answer the time and the model. Answers are shown as the model wrote them,
with their Markdown marks. It is read from the stored conversation
and follows a turn that runs. Your draft and the place in the conversation stay.

| Key | |
| --- | --- |
| `/`, then `Enter` or `Esc`; `n`, `N` | search; next and previous match |
| `j`, `k`, `↑`, `↓` | a line |
| `Ctrl+U`, `Ctrl+D` | half a page |
| `Space`, `b`, `Ctrl+F`, `Ctrl+B`, `PgUp`, `PgDn` | a page |
| `g`, `G`, `Home`, `End` | top, bottom |
| `{`, `}` | previous and next prompt |
| `[` | print it all to the terminal, for its own search and copy; `Esc` returns |
| `v` | open it as a file in `$VISUAL` or `$EDITOR` |
| `?` | these keys |
| `Ctrl+O`, `Esc`, `q`, `Ctrl+C` | close |

Answers of commands such as `/status` are not in it. An answer from before
OnlyBash kept the model with it shows only the time.

### Shift+Enter

Most terminals send the same for Enter and Shift+Enter until a program asks for more.
OnlyBash asks with the kitty keyboard protocol while it has the screen (and in tmux, xterm
and WezTerm with `modifyOtherKeys`), so Shift+Enter breaks the line without a setup in
Ghostty, Kitty, iTerm2, Warp, foot, WezTerm and Alacritty 0.16.

In VS Code, Cursor, Devin Desktop, Zed and an older Alacritty run `/terminal-setup` once. It
adds one binding, `shift+enter` sending Escape and Enter, to the terminal's own
`keybindings.json`, `keymap.json` or `alacritty.toml`. Comments and the other bindings
stay, a copy of the file is kept beside it as `….bak`, and a binding for Shift+Enter that is
there already is left alone. A file that is a symbolic link, cannot be read, or belongs to a
terminal on another computer (SSH, a remote window) is not touched: the binding is shown, to
add by hand. Nothing else in the editor's settings is changed.

Inside tmux it needs these lines in `~/.tmux.conf`; then run `tmux source-file ~/.tmux.conf`,
detach, attach again and start OnlyBash again:

```
set -s extended-keys on
set -as terminal-features 'xterm*:extkeys'
```

gnome-terminal and the terminals of JetBrains have no such key: use `Ctrl+J`, or `\` and then
Enter. So does OnlyBash on Windows outside of WSL. In Apple's Terminal, turn on "Use Option as
Meta Key" in the profile's Keyboard settings for Option+Enter.

### Keybindings

`~/.onlybash/keybindings.json` has [Claude Code's form](https://code.claude.com/docs/en/keybindings),
so a copy of its file works:

```json
{"bindings": [
  {"context": "Chat", "bindings": {
    "ctrl+e": "chat:externalEditor",
    "ctrl+k ctrl+k": "command:compact",
    "ctrl+s": null
  }}
]}
```

* Contexts are `Global`, `Chat`, `Autocomplete` (the menus of `/` and `@`),
  `HistorySearch` (`Ctrl+R`), `DiffPanel` (`/diff` beside the conversation), `Task` (a running command),
  `Footer`, `Scroll` and `PermissionPrompt` (after a block in auto mode), and in dialogs `Confirmation`, `Select`, `Tabs`, `Settings`, `Help`, `Transcript`,
  `DiffDialog`, `MessageSelector`, `ModelPicker`, `EffortSlider`, `ThemePicker` and `Plugin`. `/keybindings` lists the actions of each.
* A binding adds a key; the default one works too until `null` unbinds it.
  Two keys with a space between them are a chord: the second within 3 seconds.
* `command:NAME` runs `/NAME`, after the turn if it cannot run during one.
* A letter alone may be bound; the prompt then no longer types it. In a dialog
  it acts too, but in a search or a field of the dialog it is text.
* `Ctrl+C`, `Ctrl+D`, `Ctrl+M`, `Ctrl+[`, `Ctrl+I` and `Ctrl+H` cannot be bound.
* What OnlyBash does not have (another context or action, a key that terminals
  do not send) changes nothing, and `/keybindings` and `onlybash doctor` name it.
* A change counts at the next key, in every open session. While the file has a
  mistake, the keys from before stay and the line below the prompt says so.

The form from before keeps working: `{"bindings": {"ctrl+g": "submit",
"ctrl+l": "none"}}` maps a key to an action (submit, interrupt, cycle-mode,
help, exit, expand, clear-input, history-prev, history-next, complete,
clear-screen, search, history-search, external-editor), to another key, or to
`none`. A letter alone cannot be bound there.

### Emoji

`:heart:` becomes the emoji when you type its last colon. A colon with two characters, at the start or after a space, opens a menu of the
names; `Tab` or `Enter` takes one. About 320 common names are known. Pasted text and shell lines stay as they are.

### Files in a prompt

`explain @docs/note.txt` sends the file with the prompt, so the agent does not
spend a call on reading it. A line under the prompt says what came of each
file, also when the conversation is reopened:

```
❯ explain @docs/note.txt and @assets/font.woff

  ⎿  Read docs/note.txt (12 lines)
     Not read assets/font.woff (48.2KB, not text)
```

* A path is relative to the folder of the conversation, absolute, or starts
  with `~/`. One with spaces goes in quotes: `@"my notes.txt"`, or in single ones
  when its name has a `"`; the picker writes them. Up to 100 mentions of a prompt count.
* `@docs/note.txt#10-20` sends only those lines, `@docs/note.txt#10` only one:
  `Read docs/note.txt#10-20 (11 lines)`. So a part of a long file goes along
  too, if the file has at most 32 MB. A range that runs past the end stops
  there and says so. One that starts behind the end, or is the wrong way round,
  brings nothing and says why. If there is a file whose whole name is
  `note.txt#10`, that file is meant. The rules below are those of the whole file.
* A text file goes along up to 25,000 tokens, counted as 100,000 bytes. A
  longer one, one that is not text, and files that together would take half of
  the room before automatic compaction are named with their size, not cut.
* A picture, a PDF file and a notebook go along too: see below.
* A folder gives its names, at most 200, not what is in them.
* A file mentioned again unchanged is not sent again while it is still in the
  conversation. A changed one is.
* `Read(…)` rules hold, also for the file a link leads to: a denied file does
  not go along, a folder's list leaves denied names out, and an `ask` rule
  asks. A file outside the working folders goes along only if you typed its
  full path, it is in an added folder, or an allow rule names it.
* Only what you type counts, or choose in the picker. An `@` in pasted text, in
  a command's output, in a file or in text piped to `onlybash -p` brings
  nothing, and neither does a name that is no file (`@types/node`) or that is
  an agent, an MCP server or a repository.
* It works in `onlybash "…"`, in `onlybash -p "…"`, which writes what did not go
  along to stderr, and in messages typed while a turn runs. It does not in a
  message to a subagent, nor with `--input-format stream-json`.
* `ONLYBASH_DISABLE_FILE_MENTIONS=1`, in the shell or in the `env` of your own
  or managed settings, turns it off: the agent then gets the paths only. In a
  project's settings it is ignored.

### Pictures, PDF files and notebooks

The agent opens them with its `view_image` tool, and `@` in a prompt brings them
along: `@shot.png`, `@paper.pdf`, `@analysis.ipynb`.

| File | What the model gets |
|---|---|
| PNG, JPEG, GIF, WebP | the picture, made [smaller](guides/questions-answered.md#how-do-i-show-the-agent-a-picture) when it is too large |
| PDF, up to 10 pages | the whole file with the Anthropic API (up to 3,750,000 bytes), else a picture of each page |
| PDF, more pages | a picture of each page the agent asks for: `pages` is `"3"` or `"1-5"`, at most 20 in a call. `@` only says how many pages there are |
| `.ipynb` | the cells with their outputs and pictures. If that is too much for one call, the agent asks for some of them: `offset` and `limit` count cells |

* A damaged PNG file, such as one that was not downloaded to its end, is not
  sent: the provider would refuse the conversation with it. When a provider
  refuses a picture all the same, the pictures of the newest message that has
  some are taken out and the turn goes on.
* `pdftoppm` draws the pages. It is part of poppler: `apt-get install
  poppler-utils`, `brew install poppler`, or on Windows a build whose folder is in
  `PATH`. It runs as the agent's commands do, in the [sandbox](configuration.md#command-sandbox)
  if that is on, for at most a minute. One that lies in the project is not used.
  Without it the call says what to install.
* A PDF file or notebook has at most 100 MB. `Read(…)` rules hold as for any file.
* To a model that sees no pictures the call says so; the agent can take the
  text of a PDF file with `pdftotext`. After `/model` to another provider, a PDF
  file that went whole is opened again page by page.

### Suggested next prompt

Off unless you turn it on, because each suggestion is one more request to the
model: **Prompt suggestions** in `/config`, or the setting `"promptSuggestionEnabled": true`. After an
answer the empty prompt then shows, in grey, what you are likely to ask next. Tab
or → puts it into the prompt, where you can change it, and Enter sends it. Typing
removes it.

The request goes to the model of the conversation and repeats its last request
with one message at the end, so the provider reads the rest from its prompt cache.
There is no suggestion:

- when that cache is cold: prompt caching is off, the provider reported nothing
  read from it or written to it, or its time (`promptCacheTTL`) is over;
- after the first prompt, after an error or an interrupted turn, and in plan mode;
- while a goal is set, prompts are queued or something is in the prompt line;
- when 80% of the turn's or the conversation's budget is spent;
- in screen reader mode.

`ONLYBASH_ENABLE_PROMPT_SUGGESTION` (`1` or `0`) wins over the setting. With `-p`
there is none unless you ask for it with
[`--prompt-suggestions`](reference.md#conversation-flags).

### Recap

When you have been away for a while, one or two sentences wait for you that say
what the conversation is about and where it stands:

```
※ recap: The login test failed on a missing cookie; it is fixed and all tests pass.
```

The recap is written once at least three minutes have passed since the last answer
and the terminal is not focused. It has at most 400 characters and is not added to the
conversation. It comes only after three answered prompts, never twice in a row,
and only while the provider still has the conversation in its prompt cache (five
minutes, or an hour with `"promptCacheTTL": "1h"`), so that it costs little.
The terminal has to report its focus; in tmux that needs `set -g focus-events on`.

It is on; **Session recap** in `/config`, `"awaySummaryEnabled": false` or
`ONLYBASH_ENABLE_AWAY_SUMMARY=0` turns it off, and the variable wins. `-p` never
writes one. `/recap` gives you one at any time.

What both cost is in `/usage`, in the sums of the conversation and of the project.

### Questions that nobody answers

A question of the model waits until you answer it. With `"askUserQuestionTimeout": "60s"` (or `5m`, `10m`; `never` is the default) it
closes after that time without a key from you, and the turn goes on: the model gets what was selected until then, reads that you may be
away, and may ask again later. The last 20 seconds are counted down in the dialog, and any key starts the time again. While your terminal
says that its window has the focus, the time stands still. Permission prompts, plans and questions of MCP servers always wait, and so does
every question in screen reader mode. The setting counts in your own and the managed settings, not in a project's; `/config` has it as
"Question auto-continue timeout".

### When a rate limit stops the turn

A short limit is waited for within the turn. When the provider names an end that is
farther away (more than five minutes, or the limit of a ChatGPT plan is used up), the turn stops, and two lines above
the prompt say when it goes on:

```
  Rate limit reached · it ends 15:45
  Continuing automatically at 15:45 · esc to cancel
```

Leave the window open. When the limit ends, the conversation says
`Rate limit ended · Continuing automatically` and the agent takes the task up where
it stopped; a goal goes on as well. Permissions are asked for as always. If the
computer slept for more than 30 minutes and the limit ended meanwhile, it waits for
Enter instead.

- Esc on an empty prompt or Ctrl+C cancels the wait. It does not start again by itself for
  the same limit.
- `/rate-limit-options` shows a menu while the limit lasts: wait here and continue automatically (also after
  you cancelled the wait, after the third time, or with the setting off), do not continue
  automatically, or choose another model.
- A prompt you send, another model chosen with `/model`, `/clear`, `/rewind` and
  leaving OnlyBash end it too.
- After three times in a row without a message from you it stops.
- There is no wait when the provider names no time (nothing is guessed), when the end
  is more than 24 hours away, in a goal-max, with `-p`, and in a second window
  on the same conversation.

**Continue automatically at usage limit** in `/config`, or
`"autoContinueAtUsageLimit": false`, turns it off.

## Notifications

When you are in another window, your terminal tells you once that OnlyBash
finished, stopped with an error, or needs an answer (a permission prompt, a
question or a plan). The text names the project folder and the conversation, and
begins the answer or the question: `OnlyBash finished in web · Fix the login: All
tests pass now.` Notifications may show on a locked screen:
`"showNotificationPreviews": false`, or "Show previews in local notifications" off
in `/config`, leaves only `OnlyBash finished in web`. A goal or goal-max counts as finished when all of it is done or
paused, not after each turn.

`preferredNotifChannel` in `settings.json` says how:

| Value | What happens |
| --- | --- |
| `auto` (default) | a desktop notification in iTerm2, Ghostty and Kitty, nothing in other terminals |
| `terminal_bell` | the terminal's bell, anywhere |
| `iterm2`, `iterm2_with_bell`, `ghostty`, `kitty` | that terminal's notification, even if it was not recognised |
| `notifications_disabled` | nothing |

The terminal reports whether its window has the focus. One that does not (tmux
needs `set -g focus-events on`) counts as left after 30 seconds without a key.

**tmux** drops desktop notifications unless `set -g allow-passthrough on` is
set. `terminal_bell` needs no setting there: tmux marks the window. GNU screen
only knows the bell.

A change of `preferredNotifChannel` while the client runs counts from its next start.

**Another terminal, a sound, a message elsewhere.** `Notification` hooks run
[when OnlyBash waits for you](configuration.md#hooks), whatever the terminal and
`preferredNotifChannel`. OnlyBash starts no program for a notification by itself. In
`~/.onlybash/settings.json` (then `onlybash hooks approve --user`):

```json
{ "hooks": { "Notification": [ { "hooks": [
  { "type": "command", "command": "jq -r .message | xargs -0 notify-send OnlyBash" },
  { "type": "http", "url": "https://hooks.example.com/onlybash", "timeout": 10 }
] } ] } }
```

| For | Hook |
| --- | --- |
| Linux desktop | the command above |
| the Mac | `"command": "osascript -e 'display notification \"OnlyBash waits for you\" with title \"OnlyBash\"'"` |
| a server of yours | `"type": "http"`, as above: it gets the hook's JSON as a POST, with `session_id`, `cwd`, `notification_type` and `message` |
| Slack, or another service with JSON of its own | `"command": "jq '{text: .message}' \| curl -sS -m 10 -H 'Content-Type: application/json' -d @- https://hooks.example.com/…"` |

A `matcher` chooses the kind, such as `idle_prompt` (60 seconds after the work ended)
or `permission_prompt`. What fails there stops nothing;
the daemon's log (`onlybash logs`) says why. A project's hooks run
only after you approved them, so a repository cannot send your notifications to a
server of its own.

**Terminals with a status display.** A terminal that knows the
[Program Status Protocol](https://control-codes.page/proposals/osc-7501/) (OSC 7501)
is told whether the session works, waits for a permission or an answer, is done,
failed or is idle, and nothing of the conversation. The title then has no sign.
OnlyBash asks the terminal at the start; there is nothing to turn on. In tmux it is
tmux that would have to know it. `CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1` turns it off with
the title.

## Slow lines and odd terminals

**Over a slow line** (ssh from far away) OnlyBash writes only what changed on the
screen: a key costs its few characters and not the whole row, and when the conversation
moves up, the terminal moves the rows itself. If another program wrote over the
screen, `Ctrl+L` draws all of it again.

**Ctrl+Z** gives the shell its terminal back, and `fg` brings OnlyBash back with
your prompt as it was. A running turn goes on meanwhile, as the server does the
work. In a session opened with `onlybash attach`, Ctrl+Z leaves it instead. Windows
cannot suspend a program, and neither can a terminal that was opened with OnlyBash
and has no shell.

**When OnlyBash is killed** (`kill -9`, or the system had no memory left), a small shell
that waited beside it puts the terminal in order: the cursor, the mouse, the echo of what
you type and the shell's own screen are back. The conversation is on the
server; `onlybash -c` opens it again. Not on Windows, where the shell does that itself. `ps`
shows that shell as `/bin/sh -c : OnlyBash puts this terminal in order when it is killed`,
one for each open terminal. It does nothing but wait, and ends with its OnlyBash.

**What was tried**: tmux, tmux inside tmux, GNU screen, a window of 20 columns and 6 rows, one that
changes its size all the time, `NO_COLOR`, a terminal that answers none of OnlyBash's
questions, and a paste of 5 MB. `TERM=dumb` gets no colours, but the terminal still has to
know how to move its cursor: where it does not, use `onlybash -p` or
[screen reader mode](#screen-reader-mode).

## Accessibility

| You use | Set |
| --- | --- |
| a screen reader | `onlybash --ax-screen-reader`, or for good `"axScreenReader": true` in `~/.onlybash/settings.json` |
| reduced motion | `"prefersReducedMotion": true` in any settings file: the sign of the working line stands still, its tip does not change, and its time counts once a second. Without the setting OnlyBash follows the system, asked once at the start: GNOME's "Reduce Animation" and the Mac's "Reduce motion". `"prefersReducedMotion": false`, or "Reduce motion" off in `/config`, brings the animations back |
| another choice of colours | `/theme`: the two `-daltonized` themes tell states apart by blue and orange, the two `-ansi` themes use your terminal's own 16 colours, and `dark-contrast` and `light-contrast` have a high contrast |
| no colours | `NO_COLOR=1` |
| only a keyboard | nothing: each sheet says its keys, and what can be clicked has a key (`←` the agents, `↓` then Enter one agent) |

These are Claude Code's names, and they mean the same.

**Contrast.** Every colour of the dark and light themes has a contrast of at
least 4.5 to 1 (WCAG AA) with what is behind it: black and dark grey (`#1c1c1c`),
or white. In `dark-contrast` and `light-contrast`, which Claude Code does not have, it is at least 7 to 1
(AAA), dim text too, but for the yellow of the light one, with 6.7. `TestThemeContrast` measures it. The colours of the `-ansi` themes are
your terminal's, so only it can say.

### Screen reader mode

OnlyBash then prints plain lines, one after the other, and never draws over them:
no boxes, no colours, no moving signs. All of it stays in your terminal's
scrollback. It turns on by, the first that is set:

1. `--ax-screen-reader`;
2. `ONLYBASH_AX_SCREEN_READER` or `CLAUDE_AX_SCREEN_READER`: `1` on, `0` off;
3. `axScreenReader` in your own or the managed settings, or in `--settings`.
   A project's settings cannot turn it on or off; the start says so if they try.

The first line says that it is on, and by what: `[Screen Reader Mode: on via flag]`.
The prompt comes three seconds later, so that the line can be read out; any key
ends the wait, and `ONLYBASH_AX_STARTUP_QUIET_MS` changes it (in ms).

| A line starts with | It is |
| --- | --- |
| `you:` | your message |
| `onlybash:` | the answer; a table in it reads `Header: value. Header: value.` |
| `tool:`, `tool error:` | a tool call; how it failed |
| `error:`, `warning:` | a problem in the conversation; something to know |
| `Permission Required:` | a permission prompt that waits for you |
| `selected:` | the row of a list you moved to |
| `Cost:` | what the session cost, when you leave (if the price is known) |

- **Prompt line.** The cursor stays where you type. Only the characters you type
  or delete are written, and a deleted word or line is read out (`deleted: …`).
- **Questions.** Permission prompts and the agent's questions are numbered lists: type
  the number and Enter, or `y` or `n` where there is a Yes and a No, or Escape. Another
  number is answered with the range. Tab after a number adds a comment.
- **Lists and sheets** (`/model`, `/config`, `/resume` …) are read once; an arrow key
  reads the row it goes to, a page only what is new on it. Claude Code numbers these too.
- **A plan.** The right arrow key at its question leads to its lines: ↑ and ↓ read them, what you type is a
  comment on the line, Tab goes back to the answers. A plan is never beside the conversation here.
- **Permission mode.** Shift+Tab says the new one: `[plan mode on]`.
- **Bell.** It rings when a turn ends, a question waits, or a tool that ran longer than
  five seconds is done.
- **Turns** are marked for your terminal (OSC 133), so its key for the last prompt works.

`-p` is the same with and without it: its output is plain text already.
Left out of Claude Code's mode: `CLAUDE_AX_PREPARK_MS`, `CLAUDE_AX_ANNOUNCEMENT_HOLD_MS` and
the cursor for screen magnifiers (`CLAUDE_CODE_ACCESSIBILITY`).

## Vim keys

**Editor mode** in `/config` switches between `normal` and `vim` (setting `editorMode`, `normal` by default),
as in Claude Code. Your draft stays. The prompt starts in INSERT mode, shown as `-- INSERT --` in the footer, and
works as always; `Esc` goes to NORMAL mode, and `Esc` there interrupts a running turn. Enter sends in every mode.

| NORMAL mode | Keys |
| --- | --- |
| Insert | `i` `I` `a` `A` `o` `O` |
| Move | `h` `j` `k` `l` `Space` `w` `W` `e` `E` `b` `B` `0` `^` `$` `gg` `G` `f` `F` `t` `T` `;` `,` `%`, the arrow keys |
| Change | `x` `r` `~` `s` `S` `D` `C` `J` `>>` `<<`; `d`, `c` or `y` with a motion, a text object or doubled; `Y` `p` `P` |
| Text objects | `i` or `a` with `w` `W` `"` `'` `(` `[` `{` |
| Again, back | `.` repeats the last change, `u` undoes; a number before a command repeats it |
| Select | `v` characters, `V` lines; then motions, text objects, `o`, and `d` `x` `y` `c` `s` `p` `P` `r` `~` `u` `U` `>` `<` `J` |

At the first or last line `k` and `j` go through your earlier prompts. `/` searches them, as `ctrl+r` does; to open the
command menu press `Esc`, `i`, `/`. `?` shows the shortcuts. A `[Pasted text #1]` placeholder counts as one character.
Keys with Ctrl and `keybindings.json` work as before; vim keys cannot be rebound there. To leave INSERT mode with two
keys, set `"vimInsertModeRemaps": {"jj": "<Esc>"}` in your user settings. In the free-text row of a question the first
`Esc` goes to NORMAL mode and the next one cancels. The status line command gets `vim.mode`;
`statusLine.hideVimModeIndicator` hides the footer's text.

## Status line

`/statusline show the branch and the cost` has the agent write a script to `~/.onlybash/statusline.sh` and set
it in your settings: it shows both and asks first, and the line is there after its turn. Without words
it follows your shell's prompt, or says what is set. What starts with a program or a path
is taken as the command itself, so begin a wish with a word like "show". `/statusline delete` removes the line.

`/statusline <command>` or the setting `statusLine` shows your command's output under the footer, with its lines (up to a
third of the screen), colours and links. The command gets the session as JSON on stdin, with the names and types that Claude Code's
status line scripts read:

| Field | Value |
| --- | --- |
| `session_id`, `session_name`, `prompt_id`, `transcript_path`, `version` | `prompt_id` is the id of the prompt's task; the transcript is OnlyBash's own `transcript.json` |
| `cwd`, `workspace` | `current_dir`, `project_dir`, `added_dirs`, `git_worktree`, `repo` with `host`, `owner`, `name` |
| `model`, `effort.level`, `thinking.enabled`, `output_style.name`, `fast_mode` | `fast_mode` is always false |
| `agent.name` | only when the conversation runs as an agent (`--agent`, the setting `agent`) |
| `cost` | `total_cost_usd` (of the whole conversation, with its agents, as in `/usage`), `total_duration_ms` (since you opened or cleared the conversation here), `total_api_duration_ms`, `total_lines_added` and `total_lines_removed` (from the file snapshots, absent without them) |
| `context_window` | `total_input_tokens`, `total_output_tokens`, `context_window_size` (absent when the provider does not say), `used_percentage` of the auto-compact threshold, `remaining_percentage`, `current_usage`; OnlyBash's own `used_tokens` and `autocompact_tokens` |
| `exceeds_200k_tokens`, `permission_mode`, `vim.mode` | |
| `prompt_cache` | `warm`, `ttl`, `expires_at`, `caching_observed`, `requests`, `hit_ratio`, `cache_write_tokens`, `misses`, `expected_rebuilds`, `last_miss_at`, `miss_recache_tokens` (tokens the misses had read again); no cause of a miss |
| `pr` | `number`, `url`, `review_state` of the branch's open pull request, as in the [footer](#pull-requests) |
| `worktree` | `name`, `path`, `branch`, `original_cwd`, `original_branch`, with `--worktree`, and when the agent went into one |

`rate_limits` is never there. `COLUMNS` and `LINES` are the terminal's size.

The command runs at the start, 0.3 seconds after an answer, a compaction or a change of mode, model or effort, and every
`refreshInterval` seconds (1 to 86,400) if you set that. A new run ends the one before, and ten seconds end any. `padding` (up to half the window) indents the
text on both sides.

```json
{"statusLine": {"type": "command", "command": "~/.claude/statusline.sh", "padding": 2, "refreshInterval": 10}}
```

## Pull requests

On a branch with an open pull request the footer ends with a link such as `PR #446`: green when it is approved, yellow
while it waits for a review, red when changes are requested, grey for a draft. A narrow window has no room for it.

- `gh` is asked at the start, after a `git push` or `gh pr …` in the conversation, and after an answer, once a minute at
  most. Only in repositories you trust: `gh` reads their git configuration.
- Without `gh`, or without a login, the footer says `install gh for PR status` or `gh auth login for PR status` in a
  repository on github.com.
- `FORCE_HYPERLINK=0` leaves the text without the link, as in [answers](#elements). `ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC=1` asks for nothing.
- GitLab merge requests are not shown.

A conversation is linked to the pull requests it opens or works on: those that the output of `gh pr create`, `edit`,
`comment`, `close`, `ready`, `merge` or `glab mr create` names, and after a `git push` or `gh pr checkout` the open one
of the branch. `onlybash --from-pr 446`, or with the address, lists this folder's conversations for one, to pick from; its
address works as a search in the `/resume` list as well.

## Searching the transcript

### Searching your prompts

`Ctrl+R` opens a list of what you typed before, newest first, above the prompt. Below the list is the start of the
chosen prompt, with what you had pasted into it.

| Key | What it does |
| --- | --- |
| typing | keeps the prompts that have every word you type, in any order and case, and marks the words; words of a pasted text count too |
| `↑`, `↓` | move; `Ctrl+R` goes to the next older one, `PgUp` and `PgDn` go eight at a time |
| `Enter`, `Tab` | put the chosen prompt into the input. It is not sent |
| `Ctrl+S` | this project → all projects → this conversation |
| `Esc` | closes the list; your draft is as it was |

What you paste is kept in `~/.onlybash/history.jsonl` with the prompt, up to 256 KB for each, so a prompt that you
recall here or with `↑` in another terminal is sent whole. Prompts from before this version have neither their pasted
text nor their conversation: they are not found under "this conversation".

`ctrl+g` (outside a search) opens the prompt in `$VISUAL`, else `$EDITOR`, else `vi`; the saved text replaces the input, and an editor that fails or a file left empty keeps it. `Ctrl+R` and `Ctrl+G` can be remapped in `keybindings.json` as `history-search` and `external-editor`. The history file (`~/.onlybash/history.jsonl`) is read from its end, so start-up does not slow down as it grows, and is compacted once it passes `ONLYBASH_HISTORY_MAX_BYTES` (default 4 MiB) to the newest 1,000 entries of each project and 10,000 overall; pasted texts that do not fit in half of that size go, the oldest first. With `cleanupPeriodDays` set, prompts older than that many days leave it too.

Resuming a long conversation (`--resume`, `--continue`, `/resume`) draws its newest 200 entries straight away under a dim `… N earlier messages (scroll up to load)` row. Scrolling within a page of the top (PgUp, ↑, the wheel) loads the 200 before them, in place, keeping the lines in view where they are, until the row goes; `ctrl+f` loads all the rest in one request first, so it searches the whole conversation (PRD-049). A saved agent transcript is rendered once per width rather than on every redraw.

**Resizing the window.** The conversation is laid out again for the new width, narrower or wider: answers, prompts, output, errors, notices and replies wrap between words, and a one-line preview (the row of a tool call, an agent's activity) is cut at the edge with "…" and shows more in a wider window. Panels, questions and the notes above the prompt wrap as well. A long value in the Settings sheet goes on below its start, and the texts of `/context` go under its picture where they do not fit beside it. What is printed on a terminal without the TUI (messages, the trust question) breaks between words too; to a file or a pipe it goes unchanged. An answer printed by `-p` never gets line ends of its own, so it can be copied whole. The line at the top of the view stays there. What is on the screen is laid out at once and the rest of a long conversation in small pieces after it. In the code, a history entry is written with unbroken lines (`flowWidth`), a preview is marked with `clipLine`, and `layoutText` (`internal/tui/reflow.go`) breaks both for the window: nothing that goes into `m.history` is wrapped or cut to the width before.

An entry of 256 KB and more, such as an answer of 100,000 lines, is laid out for the new width beside the program: keys are answered meanwhile, the entry stands as it was until then, and many sizes in a row cost one or two layouts (`internal/tui/big_layout.go`).

**Strange text.** What commands, files, branches, models and other programs give is brought into a form whose width is known before a line is measured (`internal/tui/sound.go`): a tab is four columns, broken bytes are `�`, and control sequences other than colours are left out, also unfinished ones. A line break in a place of one row (the note under the prompt, an agent's activity, a todo) is a space. What goes to the terminal passes `termtext.Filter` once more. The marks that a click finds its row by end in a number drawn at the start, so no text can bring one along. How wide an emoji with joiners is, terminals do not agree on: such a row is drawn without wrapping, so at the right edge a terminal that counts more cells than OnlyBash may show a piece of the last one.

**Small windows.** The screen never has more rows than the window. When the notes, the prompt and the footer do not fit, the rows from the prompt on stay and the ones above it go, down to a window of 20 by 5; in a question the marked row stays.

`ctrl+f` searches the conversation on screen (the main one, or a viewed agent's transcript). The prompt line becomes `⌕ query` with the match counter on the right (`3/17`, `0/0` when nothing matches); the composer keeps its draft. Typing filters as you type and ignores case, for ASCII and non-ASCII letters alike. Matching reads what the transcript draws, so styled text is found as it reads (colour codes are ignored), wrapped lines included.

`enter` jumps to the first match at or after the top of the screen (wrapping to the first) and closes the prompt but keeps the matches: `n` / `N`, or `ctrl+n` / `ctrl+p`, move to the next or previous one, wrapping, and centre it. The current match is highlighted with the accent background and the others more subtly, in the visible window only. `esc` closes the search and returns to where you were before `ctrl+f`. `/search [text]` opens the same search with the query filled. On very long transcripts (over 100,000 lines) the match list is recomputed after a 30 ms pause rather than on every keystroke.

## Agents

The agent UX follows the observed Claude Code model; the research, captures
and specification live in `research/claude-code-agent-ux/`.

* **Spawn line.** A delegation renders `● Agent(<description>)`; a background
  spawn's result reads `⎿  Backgrounded agent (↓ to manage · ctrl+x a to view)`.
* **Panel.** Under the status line: `● main` plus one row per live agent —
  `◯ <name>  <current activity>   <elapsed> · ↓ <tokens> tokens`. `●` marks the
  agent on screen. The time counts on while the main conversation is idle.
  Finished agents leave the panel; failed/stopped rows linger 30s. More than six agents scroll with the selection (`… +N more`). The
  footer adds `↓ to manage` while the panel shows.
* **Agent view.** Enter swaps the transcript for the agent's session under
  `› From main`. It has no renderer of its own: a replay model is fed the
  session's recorded task events (`GET /v1/tasks?session_id=…`, then each
  task's `/events`, the same events the main view streams) through the main
  conversation's `handleEvent` and `finishTurn`, and is drawn with
  `conversationBody` and `liveView` (`internal/tui/agents_replay.go`). So the
  agent's turns look exactly like main's (prompt, tool rows and `⎿`
  results, `Thought for …`, the answer, `✻ … for … · tokens`, the call in
  flight with its ctrl+b hint, the spinner and tip above the composer), and
  any change to how main draws a conversation reaches the agent view with
  it. `TestAgentViewMatchesMain` feeds the same events to both and requires
  byte-equal output. ctrl+b there backgrounds the agent's shell. Sessions
  without tasks fall back to their transcript. The description is in the
  prompt's upper rule and the placeholder is `Message @<name>…`. Text typed
  there continues that agent's session (it is "resumed by the user").
* **Notices.** Background agents announce themselves in the main transcript:
  `● Agent "<description>" finished · 21s` (failed / was stopped variants).
* **Hub.** `← N agents` counts other sessions at work or awaiting input
  (`← for agents` when none). `←` or a click opens the hub; typing there and
  pressing Enter starts a task in a new session.
* **Spawned sessions.** `spawn_session` renders
  `● Session(<name> · <project_dir>)` with
  `⎿  Started "<name>" (<id>) · onlybash attach <name>`; `session_status`
  renders `● SessionStatus(<action> <name>)` with one status line
  (`<name> · running · 3 turns · $0.12`). When a spawned session finishes a
  turn, the transcript gets at once, also when the spawner is idle,
  `● Session "<name>" finished: completed` and the answer's first line
  under `⎿` (from `session.notice_delivered`), and an idle spawner starts a turn to
  react; when it does not, the line ends `· the agent will hear of it with
  your next message`. In the hub a spawned
  session's row starts its brief with `↳ <spawner title> · ` (`↳ spawned · `
  when the spawner has no title).
  `onlybash session list` has a `NAME` and a `SPAWNED BY` column and `--spawned-by`.
* **Sessions on remote hosts** (`spawn_session {host: "box"}`): the tool
  row reads `● Session(<name> · @box)`; in the hub the row carries an
  `@box` badge after the name and the host's last state (`✔`, `?` needs
  input, running), `⚠ … unreachable: <reason> ·` while the host does not
  answer (the session keeps running there; the row catches up when it is
  back). Enter on such a row prints `<name> runs on box: open it with
  onlybash attach box:<id>` (its transcript lives on the host; `attach`
  goes through the daemon's proxy, says `Connecting to box…` until it is
  there, and the TUI frame reads `box:<name>`);
  ctrl+x stops its turn on the host, twice forgets the row here and leaves
  the session on the host (`onlybash rm --on-host` deletes it there). The
  footer adds the remote share: `← 3 agents · 1 on box` (`· 2 remote` across
  hosts). On the host, a session started from another machine reads
  `↳ from <machine> ·`.

All values come from the API: `subagent.*` events on the parent stream,
`GET /v1/tasks/{id}/subagents` (walked recursively), each child's events (for
activity and tokens) and its session transcript.

### `/fork` and `/subtask`

Both start work that has this conversation, while you stay in it. They run
at once, also during a turn: the copy then ends before the step the turn is in.
`/fork` gives up after 15 seconds and says whether git or the daemon was slow.

| | `/fork [prompt]` | `/subtask <task>` |
| --- | --- | --- |
| Starts | a background session, a row in the agents hub | a subagent, a row in the agents panel |
| Its answer | stays there; `onlybash attach ID` opens it | comes back here as a notification |
| Without text | waits for its first prompt | says how to use it |

The model, effort, permission mode, rules, folders and budget are this
conversation's. A subtask's first request begins exactly like this
conversation's last one, so the provider's prompt cache covers it. Its cost
counts here, and a `defaultSessionBudgetUsd` ends it too. A rule that denies
`Agent(fork)` refuses it.

A copy that waits for its first prompt keeps the model, the permission mode and the
flags that leave something out, such as `--disallowedTools`; `--add-dir` and
`--allowedTools` are only sent with a prompt.

**Where they work.** A subtask works in the project folder itself, beside you. A
copy starts there too, but makes a [worktree](reference.md#worktrees) of its own
before it changes files, so that two conversations do not change the same ones:
the agent is told to call `enter_worktree`, and until then an edit is refused in the
folder, and so is a command that plainly writes a file there (`echo x > a.txt`,
`sed -i`, `rm`). What a program such as `make` writes is not seen: this stops
mistakes, and is no sandbox. The worktree starts from your current commit unless
`worktree.baseRef` says otherwise: what you have not committed is not in it.

| Here | The copy | The reply adds |
| --- | --- | --- |
| a git repository | makes its worktree when it is to change files | |
| the conversation went into a worktree with `enter_worktree` | starts in the folder it came from, stays out of yours, and is told your branch | `It runs in the origin tree, FOLDER.` |
| you started in a linked worktree (`--worktree`, `git worktree add`) | starts in the main checkout | the same |
| one of a bare repository, which has no main checkout | edits the worktree you are in | `It edits this checkout.` |
| `"worktree": {"bgIsolation": "none"}` in the settings | edits the files you have open | `It edits this checkout.` |
| no git repository, or one without a commit | edits the files you have open; with a `WorktreeCreate` [hook](configuration.md#hooks) it makes a worktree | |

The copy's worktree stays until you or the agent remove it, and with work in it only
[after a question](reference.md#worktrees).
`/branch` copies the conversation and takes you into the copy. `/subtask` works there at once,
as it does after `--fork-session`: before your first prompt in the copy the subagent has the flags,
rules and folders that the last prompt of the original was sent with, and its answer comes to the copy.

### `/tasks`

Lists what goes on or waits in the background of this conversation. `/bashes` is
the same.

| Row | Enter | `x` |
| --- | --- | --- |
| a shell or an MCP call | its output | stops it |
| a workflow | its run | stops it |
| a subagent, with its model | its conversation | stops it |
| a `reminder`, or the `loop` that sets its own pace | its whole text | removes it, after a question |
| the `goal` | the `/goal` sheet | clears it, after a question |
| a `copy` made with `/fork` | [opens it](#opening-another-session) | stops it, after a question |

The question starts on "No, keep it": `↑`/`↓` and Enter choose, `y` and `n` answer at
once, Esc cancels. Removing a loop or a goal lets the running turn end by itself. A
copy that you stop keeps its conversation, and `onlybash attach ID` opens it. Enter on
`Earlier in this session` lists what ended, copies that are through with their turn
included. At most 20 copies are listed, the newest. A copy made with an older version
is only in the agents hub.

The agent stops its own background work with the tool `kill_shell`: a command, a
workflow, or a subagent or teammate that it started itself, with all that this one
started. It cannot stop a subagent of another conversation, one that a subagent of its
own or a workflow started, or your `/subtask`.

## Side questions

`/btw <question>` asks about the conversation without adding to it, also while a turn
runs, which it does not disturb. The question and its answer stand in a sheet in place of
the prompt box, under up to five earlier questions. The model is told of the last 20, so a
question can refer to one before it. `/btw` alone shows the last one again. `/clear`,
`/resume` and the end of the program forget them.

| Key | Action |
| --- | --- |
| `Space`, `Enter`, `Esc` | close; while the answer is still to come, stop asking |
| `↑`, `↓`, `PgUp`, `PgDn`, `Home`, `End` | scroll |
| `Shift+←`, `Shift+→`, `[`, `]`, `Tab`, `Shift+Tab` | earlier and later questions |
| `c` | copy the answer as Markdown |
| `f` | go on in a [subagent](agents.md) that has the conversation, the question and the answer, and the tools |
| `x` | forget the other questions |

In [screen reader mode](#screen-reader-mode) the answer stands in the conversation's text instead.

## Slash commands

Every command is in [reference.md](reference.md#slash-commands); this table says more
about some of them. `/effort`, `/resume`, `/rewind`, `/permissions`, `/plan`, `/btw` and
others are described [at the top](#starting-a-conversation).

| Command | Action |
| --- | --- |
| `/help` | Browse General, Commands and Custom commands. General begins with how to stop, go back, see the cost and find an earlier conversation. Left and Right switch tabs, Up and Down select a command or scroll, and Esc returns to the composer. |
| `/model` | Choose a provider and model for the conversation on screen (not the launch agent): every provider from `GET /v1/models` with its models underneath, the running servers of this computer first ([Local models](configuration.md#local-models)), then the ready providers, the current model marked and selected; type to filter, ↑/↓ to select. Enter applies the choice and saves it as the default for new sessions (`provider` and `model` in user settings); Tab toggles the scope so Enter applies to this session only, and ctrl+s applies to this session only at once. The result is a short notification above the prompt, not a transcript line. Esc clears the filter then closes. Providers that need a key or sign-in are collapsed to one line saying what they need. The command menu and the help sheet name the current model in the description (`Choose a Provider and Model (currently gpt-6-luna)`), as Claude Code's `Switch model (currently …)` does. |
| `/memory` | On the per-user daemon, view user and project instruction files and the project's `MEMORY.md`, each followed by what it [imports](configuration.md#importing-files) (`from CLAUDE.md`, or `not loaded:` and why), with a note on a file that is large, cut or left out, then the scoped instruction files under **For some files (load when one is used)** with the paths they cover ("not listed in the prompt" when it has no room for them). The [learned notes](configuration.md#learned-notes) are below `MEMORY.md`, with kind, time and what they are about; `d` twice deletes one. Use ↑/↓ to select, Enter to view or edit in your editor, and Esc to close. Tab focuses Auto-memory and Space toggles learned notes for the project. The folder action opens the notes directory. |
| `/compact [instructions]` | Summarise the conversation so the next turn starts from the summary (`POST /v1/sessions/{id}/compact`); text after the command steers the summary. Refused while a turn runs. |
| `/autocompact [on\|off\|<tokens>]` | With no argument, opens the **Auto-compact window** slider (as in Claude Code): `←/→` move the `▲` along `auto · 100k … 1m`, Enter saves it (and turns auto-compaction on), Esc prints `⎿ … unchanged`. The window is saved for the model in use. `auto` stands for 400,000 tokens. Compaction starts 33,000 tokens before it is full ([Compaction](configuration.md#context-output-cap-prompt-caching-compaction)). With an argument it sets the state directly: `on`, `off`, or a threshold (`300k`). Writes `autoCompact` / `autoCompactTokens` to the user settings file; the daemon reads it before each run. `/usage` shows the share of that threshold in use; the footer warns only past 80% (`Context left until auto-compact: N%`). |
| `/goal [condition\|clear]` | Set, inspect or clear a goal. See [Working with a goal](#working-with-a-goal) for status and retry behavior. |
| `/status` | The **Settings** sheet (`Settings  Status  Config  Usage  Stats`, `←/→` to switch, esc to close) on Status: version, session id and kind, cwd, server, control socket (the session's `uds:` address other agents reach it at: `onlybash msg`, Codex, Claude Code; `unavailable: <why>` when the daemon could not open it, `(opens with the session)` before the first message, `none` on a server without sockets), agent, model, effort and where it comes from, mode, MCP servers (`2 connected, 1 failed · /mcp`), skills, setting sources, how often the server sends a failed model request again, the fallback models, the budget of conversations, goal, and instruction files that are large, cut or left out. In a session that you opened the kind reads `background job · attached`. |
| `/config` | The Settings sheet on Config: a row for each setting that people change, saved in `~/.onlybash/settings.json`. Type to search; Enter changes a row, opens the command that chooses (`/model`, `/output-style`), or puts `/config key=` into the prompt; `←/→` steps through a row with `‹ ›`. A row says when another file or a variable counts more. What your organization set cannot be changed. |
| `/config key=value …` | Save one or more settings in `~/.onlybash/settings.json`, as `onlybash config set` does: `/config theme=dark compactKeepTokens=5`, `/config permissions.defaultMode=plan`; `key=` removes one. The answer says from when it counts, and names a file that counts more. An unknown key or value is not saved, nor is a secret (`apiKey`, a token): use `onlybash auth`. `/config --help` lists the keys. Also `/settings`. |
| `/usage` (`/cost`) | The Settings sheet on Usage: a context-window bar, then the conversation's estimated cost, all of it, and what of it its agents cost since you opened it, API and wall durations, turns, and tokens with and without the prompt cache, then what all conversations spent per day, project and model of each provider (`big-model · openrouter`), and the ten that cost most (`d` today, `w` 7 days, `m` 30 days, `a` all by month, `p` this project alone or all, `r` reload; [details](configuration.md#what-was-spent)). Stats lists the session's tool calls by tool. |
| `/hooks` | The **Hooks** panel: settings files with hooks and their state (`✔` approved, `⚠` needs approval, `✘` cannot be checked, `◯` denied or off). Enter shows one file in full: event, matcher, whole command, pinned scripts, what changed since the last decision, with Approve, Deny and Back (selected first). Approve works once every line was on screen, and approves what is shown. Against another machine the panel only reads. |
| `/mcp` | The **MCP servers** panel: servers grouped as Local / Project (`.mcp.json`) / User, `✔ name  N tools`, `◌ starting…` (a slow one; the row follows it), `⚠ needs approval`, `✘ failed`; Enter opens a server's page (Status, Scope, Config, Command or URL, Capabilities, Error) with View tools, Approve / Deny / Disable in this project, Reconnect, Back. `/mcp approve\|deny NAME` still works. |
| `/code-review`, `/review`, `/security-review` | Review a change and report the findings; see [skills-and-mcp.md](skills-and-mcp.md#bundled-code-review-and-security-review). A line `✻ Reviewing <what> · N files` says what is looked at; `⚠ The diff is too large…` names the files left out of the prompt. As with every command, the first Enter in the menu fills the name in and the second runs it. |
| `/clear [name]` (also `/reset`, `/new`) | Start a new conversation with an empty context; the one before stays in `/resume`. See [Starting a new conversation](#starting-a-new-conversation). |
| `/search [text]` | Search the conversation, as `ctrl+f`: the query can be given at once, and the prompt stays open for editing. |
| `/rename [name]` | Rename the conversation; the name shows on the input rule, in the agents hub and the [terminal title](#titles). Without a name, one is made from the first prompt. While a subagent is on the screen, its main conversation, as in Claude Code. |
| `/export [--all] [file]` | Save the conversation to a file, or without a name choose the clipboard or a file. See [Exporting a conversation](#exporting-a-conversation). |
| `/background [prompt]` (`/bg`) | Keep the session in the agents hub and free the terminal; its work goes on. Reopen it with `onlybash attach <id>`. With a prompt that is given to it first: to the turn that runs, or as the next one when no turn runs or a "no" to a question ends it. |
| `/stop` | Stop this session's work, take it off the background list and leave; its conversation is kept (`onlybash --resume <id>`). In a session that you opened from another conversation it returns to the hub. As a reply in the hub (`Space`) it stops that session. `/exit` leaves without stopping. |
| `/list-agents` (`/peers`) | This session's name, its subagents, and your other sessions, newest first, with the name, state, ID and folder of each: those the agent can write to. One without a name shows what was asked last. Conversations of `-p` that ended are among them: a message goes on with them. |
| `/workflows` | The [workflows](workflows.md) that ran or run in this session. Enter opens a run, a phase, an agent; ← goes back; `x` stops the run or the agent. |
| `/tasks` (`/bashes`) | The Background dialog's list: this session's background work, reminders, goal and copies. See [`/tasks`](#tasks). |
| `/stats` | The Settings sheet on Stats: on which days you were active, and what this session's tool calls were. See [Your activity](#your-activity). |
| `/cd <path>` | Go on with this conversation in another folder. While you type the path, the folders that match are listed: `Tab` takes the marked one, `Enter` goes to what is typed. If you have not trusted it, you are asked as at a start there, and a no stays where you are. Then the settings, permission rules, hooks, MCP servers, instructions, skills and agents of the new folder apply, and no longer those of the old one, its deny rules included. The permission mode, the flags you started with, `--add-dir` and `/add-dir` folders and prompts that wait stay; what you allowed "for this session" ends, and so does bypass mode where the new settings disable it. Environment variables that the old folder's settings set get back their values of your shell. During a turn it waits for the end. From its first message there, `--resume` in the new folder lists the conversation. [`Cd(…)` rules](configuration.md#where-cd-may-go) limit where it may go. |
| `/sandbox [auto-allow\|regular\|off]` | Choose whether this project's commands run in the [command sandbox](configuration.md#command-sandbox). It cannot loosen what the settings ask for, and says so. |
| `/debug [what is wrong]` | Turn on the debug log for this session (`~/.onlybash/debug/`), unless `--debug` did, and give the model the end of it and this session's lines of the daemon's log, with keys, tokens and headers hidden. It says what the likely cause is. The log begins with the command: when the problem comes again, `/debug` shows more. |
| `/loop [interval] [prompt]`, `/proactive` | Repeat a prompt in this conversation while it is open. See [Repeating a prompt](#repeating-a-prompt). |
| `/ship [level] [pr] [+bot]`, `/steward [pr] [+bot]` | Open a pull request for your change, review it and look after it until you merge it; `/steward` only looks after it. `stop` ends the watch. See [skills-and-mcp.md](skills-and-mcp.md#bundled-ship-and-steward). The footer says `watch 10:21`: when it looks again. `Esc` on an empty prompt ends the watch too. |
| `/schedule`, `/schedule add …` | List the scheduled prompts (PRD-063), or add one: the same arguments as `onlybash schedule add`, with this project as the default folder. It shows the schedule, its expiry and next three times, then asks `Save this schedule? (y/n)`. |
| `/restart` | Start this terminal's OnlyBash again on the same conversation, also `/update`. Settings, hooks, MCP servers, instructions and skills are read anew. When `onlybash update` or an installer put a new version in place, it is the new version that goes on; the line above the prompt offers that after a turn. During a turn it waits for the end. What runs in the background goes on. It downloads nothing itself. With a new version it does not leave messages that wait or a stashed text behind: it says so and stays. |
| `/notifications` | What waits for you (a new version, MCP servers that need a sign-in or an approval, the warnings of the start), then the last 50 lines that showed above the prompt for a moment, newest first. Such a line goes by itself when its few seconds are over, also while nothing is typed. |
| `/restart-daemon` | Restart the per-user daemon on this build (PRD-052). When tasks or background shells run, it lists them and asks `Restart the daemon? (y/n)` first; then the session reconnects to the new daemon (`↻ daemon restarted · <url>`). A session on a named `--server` is told to restart that server itself. A handover started by a newer client is followed the same way: `↻ the daemon is switching to the newer build…`, then `↻ daemon switched to the newer build`. |
| `/exit`, `/quit` | [Leave](#leaving-a-conversation). |

### Opening another session

A session that you open in the agents hub (`←`), in `/tasks` or with `onlybash attach`
becomes the conversation of this terminal, as in Claude Code. Every command, `!` lines
and what you type are about it; the conversation before is not touched by them.

**The conversation that you leave** goes to the background. Its turn and its goal go on,
what you typed and did not send is there again when you come back, and a question that
waits for your answer stays with it: the hub shows `Needs input`. One without a message
is only left. While a `!` command of yours runs, or the conversation is being summarised, another
session is not opened, and a sentence says so. What waits in the queue, `!` lines and commands too,
stays with the conversation and goes on when you are back; when you leave OnlyBash, the question
before it names it. A message that the running turn has already taken is read by that turn. What you
enter while the other session opens waits in the queue as well.

**Where the keys lead.** `←` on an empty prompt and `Ctrl+Z` open the hub. Enter on a row
opens it, and `Esc` in the hub returns to the conversation that this terminal began with.
`Esc` in an idle session does nothing. After `onlybash attach` in a shell, `Ctrl+Z` leaves
to the shell instead.

**What the session goes by:**

| | In the session that you open |
| --- | --- |
| Folder, with its settings, rules, hooks, skills and MCP servers | The session's own. If it is another one that you have not trusted, [you are asked](configuration.md#trusting-a-folder) before anything in it is read; "No" leaves you where you were. With `onlybash attach` too: there the shell has it back |
| Folder that is gone | The hub says so and does not open it. `onlybash attach` opens it in the folder of the shell |
| Permission mode, flags, model, effort | The session's own ([flags](#flags-when-you-open-a-conversation-again)), not those of this terminal |
| Flags of this terminal that take something away: `--disallowedTools`, `--tools`, `deny` and `ask` rules in `--settings` | Hold as well, for what you send from here and the turns that follow from it (a background agent's answer, the next turns of a goal). The session does not keep them, and what reaches it from elsewhere does not go by them. A line says so once |
| `--restricted`, `--safe-mode`, `--bare` of this terminal | Such a terminal opens only sessions that have the flag too, and says so: open others with `onlybash attach ID` in another terminal |

The last two hold for the whole terminal, also when you open a third session from the
second. When something fails on the way, such as a daemon that went away, you stay in, or
return to, the conversation where you were, and a sentence says why.

A subagent is not a session: its view lies over its conversation, and commands there act
on that conversation.

A command that waits in the queue runs in the conversation in which you typed it.

### Repeating a prompt

`/loop 5m check whether CI is done` gives the prompt now and then every five
minutes, as Claude Code does; `/proactive` is another name of the command. The interval is a number with `s`, `m`, `h` or `d`,
rounded up to whole minutes, or words at the end, as in `every 2 hours`.

- **Without an interval** the model says after each turn when it goes on, a minute to
  an hour later, and why, or ends the loop when nothing is left to do.
- **Without a prompt** it goes on with unfinished work, looks after the branch's pull
  request, and then tidies up. Your own text for that goes into `.claude/loop.md` of
  the project, which counts once you trust the repository, or into
  `~/.claude/loop.md`; 25,000 bytes of it are read, again at each turn.

The model can also set reminders for itself: ask for `remind me at 15:00 to push`, or
ask which ones there are and to delete one. The tool is `reminder`; the rule names
`CronCreate`, `CronDelete`, `CronList` and `ScheduleWakeup` mean it too.

- The footer shows the time of the next one: `loop 10:21`, or `reminder 10:21`.
- `Esc` on an empty prompt ends a loop that waits and sets its own pace. One with an
  interval ends with `x` in [`/tasks`](#tasks), when you ask the model to delete it, or
  with `onlybash schedule rm ID`.
- They run only while the conversation is open in a terminal, or listed in the agents
  hub as one in the background, and between turns. Once you close the terminal or use
  `/stop`, nothing more runs. What was due meanwhile is not made up for.
- When you resume the conversation, those with an interval go on, and a reminder whose
  time has not come yet still comes. A loop that sets its own pace is over after
  `/stop`, or if its next turn was due while the conversation was closed.
  `onlybash schedule list` says which ones only wait.
- A turn that one starts has the permissions of the conversation. It starts only
  skills that the model may start itself.
- A conversation has at most 50, and a repeating one ends after 30 days.
- `ONLYBASH_DISABLE_CRON=1` turns them off, as does a deny rule for `CronCreate`.

For work that should run without an open conversation, use `/schedule`.

### The changes (`/diff`)

`/diff` lists the changed files with their added and removed lines, also while the agent works. From
110 columns it opens [beside the conversation](#beside-the-conversation); in a narrower window, and
for a screen reader, it takes the prompt box's place. There it reads the files when it opens:

| Key | |
| --- | --- |
| `↑`/`↓`, `pgup`/`pgdn`, `home`/`end` | choose a file, or scroll the open one |
| `enter` | open the file |
| `esc` | back to the list, then close |
| `ctrl+x b` | compare with: the last commit (at first), where the branch left the default branch, the files as this conversation found them. Kept for each repository, in `~/.onlybash/diff-bases.json`, for the panel too |
| `tab` in the list | show what one turn changed (`T1`, `T2`, …), or `Current` again |
| `tab` in a file, then `enter` | `ask`: put the file's changes into your prompt, as a pasted text. Another file's replace them |
| `←`/`→` | another repository: those of `/add-dir`, or those directly in a folder that is none itself |

Tests, lock files and generated files are folded into one line; `enter` on it lists them. What a turn
or the conversation changed comes from the snapshots of [`/rewind`](configuration.md#file-snapshots).
So it has what commands changed, too, but also what you or another conversation changed while a turn
ran. Of a turn that still runs it is what the files are now. A submodule is one entry, when its commit changed.
No diff program or filter that the repository names is run.

Added and removed lines keep their `+` and `-`, in bold and in the theme's colour for them; the code
after it is coloured by its language ([Elements](#elements)), and what has no colour of its own takes that
of the line. The themes for people who cannot tell red from green have orange and blue here.

#### Beside the conversation

The panel has the list on top and the changes of its files, one after the other, below. The prompt
keeps the keys.

* `/diff` again, or a click on `✕`, closes it. In a window that gets narrower than 110 columns it is
  hidden until there is room again.
* It is read again after each command of the agent, each `!` command and each turn: one read at a
  time, beside the screen, and with a pause as long as the last read took (5 seconds at most). During an
  unfinished merge, rebase, cherry-pick or revert it stays as it was; the first read after that is
  the next of these.
* It opens by itself when the conversation first changes a file and the window has 144 columns; after a
  `/diff` of your own, in this or an earlier conversation, 110 are enough. Closed, it stays closed, in
  later conversations too, until the next `/diff`. It does not open by itself when the daemon is on
  another machine.
* Click a file to go to its changes, `[ask]` to put them into your prompt, `source` for one turn's
  changes (`↑`/`↓` and `enter`, or a click), and the line of tests and generated files to list them.
  The mouse wheel scrolls the changes. `ctrl+↑`/`ctrl+↓`, or `alt+↑`/`alt+↓`, scroll a list that is too long.
* At first it shows the uncommitted changes of this conversation. Those from before fold into one
  line: files that no finished turn changed and that were last written before the conversation began.
  A program that keeps a file's old date, such as `cp -p`, can put it there until the turn ends.
  `ctrl+x b` goes on to all uncommitted changes, then to those of the branch.

### What a command changed

Under a command that changed files stand their names and the changed lines, 20 of them; the
[transcript view](#transcript-view) (`Ctrl+O`) has up to 200. It is for you, and not sent to the model:

```
● Bash(sed -i s/8080/9090/ server.go)
  ⎿  (No output)
     Changed server.go (+1 -1)
       12   func main() {
       13 - 	port := 8080
       13 + 	port := 9090
```

* In auto mode and bypass mode it is on. `"bashEditDiffEnabled": true` in your own settings turns it
  on in every mode, `false` turns it off, and `ONLYBASH_BASH_EDIT_DIFF=1` or `0` goes before both. A
  file of the project can only turn it off.
* It compares a snapshot from before the command with one from after it, in the folder of the
  conversation, in Git or not. What you or another program change meanwhile is in it too. Files that
  Git ignores are not.
* Not looked at are commands that only read, those in the background, and Git commands that put other
  files in place, such as `git checkout`, `git stash` and `git pull`.
* A command waits for the two snapshots. When one takes longer than two seconds there are none in that
  project for ten minutes. Without [file snapshots](configuration.md#file-snapshots) there are none.
* `PostToolUse` hooks get it as [`tool_response.bashEditDiff`](configuration.md#hooks).

### A file beside the conversation

In a window of at least 110 columns a path in an answer or in a call is underlined when it names a file of the
project, and a click shows that file at the right, where [`/diff`](#the-changes-diff) is else.
`internal/tui/app.go:120`, `app.go:120-140` and `app.go#L120` open it at that line, which has a `❯`.

| Key | What it does |
| --- | --- |
| `↑` `↓` `PgUp` `PgDn` `Home` `End` | scroll the file, until you type something else; a click on the file gives them back |
| `Ctrl+↑` `Ctrl+↓`, `Alt+↑` `Alt+↓` | scroll it by a line at any time, as does the wheel over it |
| `Esc`, a click on `✕` | close it. The changes of `/diff` come back when they were there |

A question that comes up while the file has these keys waits: `Esc`, or a click on the question, gives it the keys.

* A path counts from the folder of the conversation, else from the top of the repository. A file
  outside the project, also behind a symbolic link, is no link; nor is a folder, a path of another machine
  (`\\server\share`), or anything when the daemon runs on another machine.
* It is read when you click, up to 2 MB, and shown by OnlyBash itself: no other program is started, and
  the terminal gets no address to open. Control and invisible characters are written out, `\u001b`.
* Not in [plain or screen reader mode](#screen-reader-mode), nor when clicks are turned off. In a block
  of code and in the output of a command nothing is a link, nor is a path that the end of the call's line cuts.

### Starting a new conversation

`/clear` (also `/reset` and `/new`) starts a new conversation, as in Claude
Code: the next prompt reaches the model without anything said before. To go on
in the same conversation with less context, use `/compact`.

* The earlier conversation is kept whole. The reply names the command that goes
  back to it (`/resume ses_…`); it is also the first row of `/rewind`, until you exit or
  resume another one. `/clear release-prep` gives it that name, and the new one
  starts unnamed. Without a name, one you gave with `--name` or `/rename` stays
  for the new conversation as well.
* The session is made with its first prompt, so clearing twice leaves no empty
  conversations.
* During a turn, `/clear` waits in the queue for its end. What you queue behind
  it opens the new conversation; it is not given to the running turn.
* Background commands, agents and a goal-max keep running in the earlier
  conversation and report there. The reply counts them; `/resume` shows them
  again. Schedules are not touched, also those with `--session`.
* A `/goal` set in this terminal is removed, and the reply repeats it. One that
  another terminal follows stays with its conversation, and so does everything
  a second terminal shows.
* Cost, tokens and times in `/usage` start at zero. The model, the effort and
  the permission mode stay as they are.

There is no command that only empties the screen. `Ctrl+L` draws it again.
`/clear` runs the `SessionEnd` [hooks](configuration.md#hooks) with reason
`clear`, and `SessionStart` with source `clear` before the next prompt.

### Your activity

`/stats` shows a map of the last weeks, a column for each week with its days from Monday to
Sunday: a fuller square is a day with more tokens, a dot one without any. Below it are the
active days, the longest streak of days in a row and the current one, the most active day, the
favourite model (the one with the most tokens), the tokens of each model, and the tool calls of
this conversation.

* The keys are those of `/usage`, which has the costs: `d` today, `w` 7 days, `m` 30 days, `a` all,
  `p` this project or all, `r` reload. The map and the streaks always go over all days.
* A day is active when a model replied, to a subagent or a workflow too. It counts from what
  was spent, not from conversations, so deleted ones count and those with
  `--no-session-persistence` do not. Days are those of this computer's time zone.
* A streak goes on until the end of the next day: today without activity does not end it yet.
* With a [screen reader](#screen-reader-mode) or without colours the map is a line for each week, in words.

### Exporting a conversation

`/export notes.md` writes the whole stored conversation, also the part not
loaded on screen: prompts, answers, and each tool call with its result, in
order. A name ending in `.md` gives Markdown, any other plain text; a name
without an extension gets `.txt`. Relative names start in the current folder,
and `~` and quoted names work. A stopped turn ends with
`Interrupted`. A notice stands before an answer that broke off, and before one of
another model, as in the conversation. A file that is already there is kept.
`/export` alone offers the clipboard or a file, and there asks before it
replaces one. From a shell, `onlybash session export ID|NAME [FILE]` does the
same for any stored session, with `--force` to replace a file.

A tool input or result over 40 lines or 4,000 bytes is cut with a note of how
much is missing and of which fields (`stdout`, `content` …); `--all` keeps
everything that is stored. Of very long output the conversation itself has only
the start and the end: a line under the result says how much is not there, and
names the file with all of it if there is one. `Ctrl+O` shows the same line. Colours and control sequences are
removed. New files, and files that were replaced, can be read only by you.
Check a file before you pass it on: it holds whatever the commands printed.

Not in it: the model's reasoning, `!` shell lines and slash commands with
their replies, and, during a turn, its latest steps. Messages that `/compact`
replaced are there only as their summary.

## Working-state animation

Measured in tmux with Claude Code 2.1.346:

* The working glyph pulses outward and inward through `· ✢ * ✶ ✻ ✽ ✻ ✶ * ✢` in roughly two seconds, resting longest at the ends.
* The working verb (`Pondering…`, `Brewing…`, `Orbiting…`, …) persists across
  frames for the turn.
* The verb line gains `(Ns · ↓ N tokens)` once the model has produced output, or
  `(Ns)` after 10s without any, as in Claude Code.
* A dim `⎿ Tip: …` line rotates under the spinner every ~8s. While a refused
  model request waits to be retried (`model.retry`), it is replaced by a
  yellow countdown: `⎿  Rate limited · retrying in 8s · attempt 3/10` (also
  `Provider overloaded`, `Provider error 503`, `Connection failed`,
  `Response interrupted`), cleared when the model answers. For a rate limit a second line says how to end
  the wait: `esc to stop, then /model for another model`; no fallback model takes
  over. For an overloaded server the second line names whom to ask:
  `Overloaded: gw.example · ask whoever runs it`, for Anthropic's own
  `see status.claude.com`. `-p` says it on stderr. `onlybash run`
  prints the same as `↻ <reason> · retrying in 8s · attempt 3/10` on stderr.
* A provider that sends nothing for 20 s (`model.waiting`) is said in the same
  place: `⎿  Waiting for the provider · will retry in 9m 40s · check your network`.
  After the last try it says `will give up in`, with a fallback model `will ask another model in`. For a provider on this computer the
  end is `the model may still be loading`. In a narrow window the end has a row of
  its own. It goes when a part of the answer comes; a keep-alive signal starts the
  time anew and leaves it there. The time is 10 minutes until the answer begins and
  5 minutes once it has begun (`API_TIMEOUT_MS` sets both), or 30 s while there is no connection yet. `onlybash run` prints it on stderr, `-p` does not.
* When another model takes over (`model.fallback`), the wait goes away and a
  line says so: `⚠ Switched to B because A is not available. …`. It is there
  again when the conversation is opened later.
* When earlier replies have no reasoning to send back to a provider that needs
  it (`model.reasoning_off`), one dim line per run says so: `✻ Thinking is off:
  3 earlier replies have no reasoning to send back · /compact restores it`.
* A provider that refuses the effort level (`model.effort_off`) is asked again
  without it, and one yellow line says so: `⚠ gw takes no effort level for
  MODEL, so effort low is left out for now …`. When it refuses only the level, the next
  lower one runs: `⚠ gw does not take effort max for MODEL. It takes low, medium, high. So it runs at
  high for now.` `onlybash run` and `-p` print it on stderr.
* An effort in `ONLYBASH_EXTRA_BODY` that is above `maxEffortLevel` is not sent
  (`model.effort_limited`); such a line says so once in a conversation.
* A hook of the administrator that gave no answer (`hook.missed`) is a yellow line: `⚠ Your administrator's
  PreToolUse hook "check" took longer than 5s. The run goes on without it.` Of your own and the project's hooks a
  dim line names a `PreToolUse` hook that failed: `PreToolUse hook failed: ./check.sh`.
* What else a refusal said about the model (`model.learned`: the longest reply, no
  pictures, no temperature, another API, or that the credit pays for a short reply
  only) is such a line too, with the time until which OnlyBash goes by it. See
  [What refusals teach](providers.md#what-refusals-teach).
* At 80% of a dollar budget (`budget.warning`) one yellow line says so:
  `⚠ $4.10 of this conversation's $5.00 budget is spent (82%). …`. Only you see it,
  not the model ([budgets](configuration.md#budgets)).
* A dollar budget on a model without a price (`budget.unpriced`) gives one
  yellow line per run: `⚠ the $5.00 budget cannot be enforced: no price for
  MODEL (set modelPricing)`. `onlybash run` and `-p` print it on stderr.
* When the disk is full, read-only or over quota (`storage.failed`), one yellow
  line per conversation says what is not saved and what to do: `⚠ this
  conversation cannot be saved: the disk is full. It goes on in memory. …`.
  `onlybash run` and `-p` print it on stderr.
* A permission mode that could not be stored (`permission_mode_unsaved`, or
  `permission.unsaved` in a turn) applies all the same: `⚠ The permission mode
  manual applies now, but it could not be stored: …`. A stricter mode that did
  not reach the server at all stays in the footer and is sent again every 3 s
  until it has.
* A turn that waits more than 2 s for a file snapshot (`snapshot.waiting`)
  shows `✻ Saving the project's files for /rewind…`. The model reads the prompt
  meanwhile; what it then runs waits for the snapshot. One that could not be
  taken (`snapshot.failed`) shows `⚠ /rewind cannot put this turn's files
  back: REASON` once per project and reason.
* The prompt is free as soon as the answer is whole. The snapshot of what the
  turn left is taken after that; what the next prompt runs, `/rewind` and
  `/diff` wait for it. A file you edit in the meantime counts as yours:
  `/rewind` names it and asks before it puts it back.
* A running foreground Bash row shows the command's newest output (up to 5
  dimmed lines under a `⎿` connector, from `tool.output`), replaced in place
  and removed when the result row is drawn. The Background dialog's shell page
  follows a running shell by offset instead of re-reading its whole log.
  `onlybash run --verbose` and `-p --verbose` (text output) append the new
  lines to stderr as `  ⎿ line`: at most 8 per update, `…` where lines were
  left out. A progress bar is printed again every 5 s and at its end.
* `/usage` shows `Prompt cache`, for the main conversation since the start or
  `/clear`: the requests, the share of the prompt tokens read from the
  provider's cache with tokens read and written, the misses, expected rebuilds
  after a compaction, and whether the cache is still warm (how long the
  provider keeps it, and how long ago the last answer was). A miss is a request
  that read at least 2,000 tokens and over 5% less than the one before left in
  the cache: after a pause, or another model, effort level or tool list. The
  number after it is what had to be read again at the full price.
* The footer gains `· esc to interrupt` while a turn runs.

## Non-goals

No writing to stdout when not a TTY, no animated colour gradients, no emoji in
status information. Quiet, dense, scannable.

## Captured reference

How Claude Code's screen looked when this one was made is in
[tui-reference.md](tui-reference.md).

### Leaving a conversation

`/exit`, or `Ctrl+C` or `Ctrl+D` twice on an empty prompt. The work itself is in the daemon, so most of it goes on without the terminal:

| When you leave | |
| --- | --- |
| A running turn, commands and subagents in the background, `/goal-max` | go on; the shell says so: `Goes on in the background: the turn, 1 shell` |
| Workflows and their agents | stop. A session in the background keeps them |
| Reminders and a `/loop` that waits | wait until the conversation is open again. A session in the background keeps them |
| A `/goal` | pauses until your next message there. In a session in the background it goes on |
| Messages and commands that still wait in the terminal | are not sent |
| Monitors of a plugin | stop, without a question, as in Claude Code |

If one of rows two to five applies, OnlyBash names it and asks first: stay (also `Esc`), leave, or, where that keeps something going, move to the background and leave, as `/background` does.

After a conversation with at least one turn the shell shows how to come back, with the options you started with that still matter:

```
Resume this session with: onlybash --strict-mcp-config --resume ses_…
```

Options that the conversation keeps itself (`--model`, `--provider`, `--agent`, `--permission-mode`) and `--token` are left out. After `/cd` a `cd` to the new folder stands before it; for a worktree that is kept the line is `To go on there: …`. Nothing is printed with `-p`. A script that starts OnlyBash puts its own name there with [`ONLYBASH_RESUME_HINT_COMMAND`](env-vars.md).

### Reopening a conversation

Run `onlybash --continue` (`-c`) to reopen the most recent top-level conversation in the current project. Run `onlybash --resume` (`-r`) to search the project's conversations, then use Up, Down and Enter to select one. A session ID opens directly. A name opens the conversation of this folder, or of another worktree of the same repository, that is called exactly so. If two are called so, or none, the list opens with the name as its search; with `-p` it is an error that says their IDs. In a folder without conversations the list opens empty, and `Ctrl+A` shows those of all projects. Typing finds a conversation by its title, ID or newest prompt at once, and then by any prompt or answer in it: matches from the messages are added below as the server reads them, newest conversation first, each with the line that matched. Typing again starts over. Esc stops a running search, then ends the typing (what was found stays), then closes the picker. The phrase must be in one line; tool output is not searched, nor what a compaction replaced by its summary. The picker shows conversations started in this folder and says so; see [the keys of the picker](#the-keys-of-the-picker) for the others. The client restores the server transcript and sends the next turn to the same agent and session. The daemon keeps its list of conversations across restarts. A shared `onlybash server` does so only with PostgreSQL.

#### The keys of the picker

The same picker opens with `/resume`. A row has the title, `bg` for a conversation of the background, the age, the git
branch, the size of the conversation and its ID. A narrow window leaves out the last ones first, never the title.

| Key | What it does |
| --- | --- |
| `↑`, `↓`, or `k`, `j` | move |
| `Enter` | open the conversation |
| `Space` | show the end of the conversation (its last 60 messages); `↑`/`↓` scroll, `Space` goes back, `Enter` opens it. While you type a search, `Ctrl+V` does this |
| `Ctrl+R` | give it another name |
| `/`, or any other letter | search. A pull request's address finds the conversations that worked on it |
| `Ctrl+A` | the conversations of all projects, or of this folder again |
| `Ctrl+W` | those of all worktrees of this repository; only where there is more than one |
| `Ctrl+B` | only those of the branch you are on, or all again |
| `Ctrl+E`, `Ctrl+S` | archive, show the archived ones (below) |

Which folder a conversation opens in:

- In another worktree of the same repository: there, in this terminal. If you have not trusted that folder, you are asked.
- In another project: it is not opened. The command for it (`cd … && onlybash --resume …`) is on your clipboard and on the screen.
- Its folder is gone: here.

The branch is the one at the end of the last turn. Conversations from before this version have none until their next turn.

**Archiving.** In the picker, `Ctrl+E` archives the highlighted conversation and `Ctrl+S` shows or hides the archived ones, marked `archived`; `Ctrl+E` on one of those brings it back. An archived conversation is not listed, `/resume <n>` does not count it and `--continue` skips it, until you bring it back or send it a message. Nothing is deleted: its ID and its exact title still open it, and work that goes on in it goes on. [`cleanupPeriodDays`](configuration.md) deletes it for its age like any other.

A resumed conversation keeps its permission mode, as in Claude Code, unless `--permission-mode` or `--dangerously-skip-permissions` names another:

| How | Mode it continues in |
| --- | --- |
| `--continue`, `--resume <id or title>` | Its own. `bypassPermissions` is not taken up again: it starts in the mode of a new conversation, and says so. So does a copy with `--fork-session`, also of a conversation in the background |
| Picked from the `--resume` list, or `-p --resume` / `-p --continue` | That of a new conversation, or its own when that allows less. With `-p` also for a conversation in the background |
| `/resume` | That of this terminal, or its own when that allows less |
| `attach`, or a conversation whose turn is running | Its own, `bypassPermissions` too |

A conversation that a version before this rule ran last in `bypassPermissions` continues in manual mode, once: that version did not store a later change.

#### Flags when you open a conversation again

As in Claude Code, a conversation in the background keeps the flags it was started with, and an ordinary one does not:

| How | Its flags |
| --- | --- |
| `--continue`, `--resume`, the picker or `/resume` on an ordinary conversation | Not kept. Give them again, as in `onlybash --continue --disallowed-tools "Bash(git push *)"`. `--restricted` stays in any case |
| The same on a conversation that is or was in the background, also after `onlybash stop`, `--bg --resume`, `attach` (any conversation), and what you write to a session in the hub | Kept |
| `-p --resume` / `-p --continue`, any conversation | Not kept: give them again. A `-p` run changes nothing in what the conversation itself keeps |
| `/clear` in a conversation that keeps its flags | The new conversation has them too |
| The browser | A conversation that goes on keeps them, a new one begins without them and says which |

This is about `--allowedTools`, `--disallowedTools`, `--tools`, `--settings`, `--setting-sources`, `--add-dir`, `--bare`, `--safe-mode`, `--mcp-config`, `--strict-mcp-config`, `--plugin-dir`, `--disable-slash-commands`, `--require-hooks`, `--fallback-model`, `--agents` and the system prompt flags. They are those of the last prompt that a person sent to it, including the `/background` that sent it there. A line names them when the conversation opens, and `/permissions` shows their rules.

* A flag that you give when you open it replaces the kept one, and the others stay: `onlybash --resume ID --tools default`.
* With `/resume` and in the hub this terminal has flags of its own. What either leaves out stays out. When you go on to an ordinary conversation, the terminal's own flags apply again.
* When the flags cannot be used any more, because the folder of a `--plugin-dir` is gone or the settings cannot be read, the conversation is not opened and a sentence says why. `--settings FILE` is kept as it was read at the start, so the file may change or go. A folder of `--add-dir` that is gone is left out.

Launch a named background session with `onlybash --bg --name "release review"`. Omit the prompt to start it idle, or supply a prompt to submit a task and return to the shell. The command prints a session ID. Resume that ID with `--bg --resume ID` to continue it. When a task is already running, the CLI copies its conversation into a separate session before submitting more work.

Use `onlybash attach <id|name>` to open a session across projects. An ID prefix or part of the display name works if it matches one session. Ambiguous names list the matching IDs. The client restores conversation history and follows any active task. It works in the session's folder: when that is another one that you have not trusted, `attach` asks first, and "No" ends it. Without a terminal nobody is asked: in a pipe it prints the session's ID and name and ends, as before. Left on an empty prompt opens the hub. Ctrl+Z, or ctrl+c twice, detaches to the shell and leaves the server task running (Esc stops it). `onlybash -c` / `--resume` on a background session attaches the same way, so leaving never cancels its turn. An attached session keeps its permission mode (`bypass permissions` stays bypass) unless `--permission-mode` or `--dangerously-skip-permissions` is given; so does [a session opened from another one](#opening-another-session).

### A conversation open in two places

While another terminal shows the same conversation, both say so in a dim line
above the prompt: `This conversation is open in another terminal too; the two
can't see each other's work` (a narrow terminal shows `Open in another
terminal too`). When the other one is closed, or shows another conversation, the
line goes and `No longer open in another terminal` appears for a few seconds.
A terminal that was killed is gone after 4 s; one whose connection was lost
without a word (a laptop that sleeps, with `--server`) within 90 s.

When the conversation goes back to an earlier message in the other place, a terminal or the
[browser](web.md), it is drawn anew here, with a line that says so; after the turn, when one
runs. What you were writing stays.

What each place sees of the other:

| Open in | What each shows | Whose prompt runs |
| --- | --- | --- |
| Two terminals | Only its own prompts and answers. What the other did meanwhile is on screen after `/resume`; the model knows every turn that had ended when yours began | Both, at the same time |
| A terminal opened (`--resume`, `attach`, the hub) while a turn runs | That turn, live, in both | The running one; a prompt typed in either is handed to it, and shows in both |
| A terminal, then `--bg --resume ID` | The terminal nothing new | `--bg`, in the same session; while the terminal's turn runs, in a copy of the conversation |
| A terminal, then `-p --continue` | The terminal nothing new | `-p`; while the terminal's turn runs it stops with `session … is still working` and says what to do |
| Another machine (`--server URL`) | As two terminals | As two terminals |

Nothing typed in either place is lost: two turns that run at the same time are
both kept in the conversation, in the order of their prompts, and the next
turn knows both. A prompt typed during a turn goes to the turn of the terminal
it was typed in. `-p` and `--bg` are not terminals: the line does not count
them. Use `--fork-session` to continue in a copy instead.

### Input during a turn

Ctrl+S stashes the current draft. The composer clears and shows `draft stashed` above it. When you have sent something else, a message, a command or a `!` line, the draft is back in the composer (`draft restored`), as in Claude Code; a stashed `!` line or `/` command stays where it is, so that it does not run with what you type next. Ctrl+S with an empty composer restores any of them at once. Stashing another draft replaces the first.

A background agent's permission prompt opens in place of the prompt box, titled with the agent (`Edit file · @writer`), whatever you are doing in main (with a draft in the prompt line it waits, like any prompt); answering it lets that agent go on, and esc refuses that one action without stopping main's turn.

Agents (`Agent(…)`, the `task` tool) always run in the background: the row reads `Backgrounded agent (↓ to manage · ctrl+x a to view)`, the prompt stays free, and when an agent finishes while main is idle a turn starts so main hears its answer. A `/goal` is not judged while its background agents still work; the check runs after the turn their answers wake.

Enter queues messages, slash commands and shell commands in order, while a turn, a `!` command or `/compact` runs. Messages that wait one behind the other go as one turn. Commands that only show something or change a setting for the next turn run at once instead, as Claude Code's immediate commands do: `/help`, `/model`, `/effort`, `/status`, `/config`, `/usage` (`/cost`), `/stats`, `/context`, `/list-agents`, `/hooks`, `/mcp`, `/memory`, `/skills`, `/skill-doctor`, `/plugin`, `/tasks`, `/doctor`, `/import`, `/keybindings`, `/changelog`, `/statusline`, `/theme`, `/scroll-speed`, `/color`, `/permissions`, `/output-style`, `/diff`, `/copy`, `/btw`, `/autocompact`, `/rename`, `/export`, `/search`, `/quit`, `/stop`, and `/background` (`/bg`), which frees the terminal and leaves the turn running. Queued prompts are drawn as one block below the transcript, after a blank line, with one `⎿ Queued · ctrl+x ctrl+s to send now` line under them. A prompt typed during a turn goes to the running turn at once (`POST /v1/sessions/{id}/messages`) and the agent reads it at the next tool boundary, as Claude Code: it shows as queued until then and joins the conversation where it was read (`user.message`). Commands, shell lines and prompts the daemon refuses (no turn running) wait for the turn to end; prompts a failed or interrupted turn never read go back to the front of the queue. Up from the first row of the prompt takes back all queued messages and commands, one on each line, ahead of what you had typed; Enter queues the text again as one entry, and each of them is in the input history. A message that the running turn has read already stays in the conversation, and nothing of the queue goes out until the daemon has said which ones those are. `!` lines come back only when nothing else waits and the prompt is empty (it then switches to shell mode); otherwise they stay queued and run after the turn. Messages you sent, queued or not, are gray until the model starts on them. Esc, or ctrl+c while a turn runs, stops that turn: the task is cancelled on the daemon (`POST /v1/tasks/{id}/cancel`), so the cancellation is recorded for every terminal showing the session, and queued input goes as the next turn. Ctrl+X followed by Ctrl+S is **send now** (Claude Code's chord since 2.1.281): it does not cancel the turn or the tool it is running. Queued prompts are posted to the running turn at once (`POST /v1/sessions/{id}/messages`), and a foreground shell the turn is waiting on is moved to the background (`POST /v1/tasks/{id}/background`) so the tool returns as "manually backgrounded" while the shell keeps running; at the next tool boundary — or the end of the current response — the model reads the prompts. Slash commands and `!` shell lines still wait for the turn to end. In an agent view, send now moves that agent's foreground shell to the background. The queue belongs to the open terminal client.

`Ctrl+X Enter` queues what is typed for the end of the turn: a message then does not go into the running turn at its next step, and a command such as `/status` waits too. It does not mind an open menu. With no turn running it sends.

When ↓ moves the focus to the agent list (or the background-shell count) under the footer, the input bar hides its cursor; ↑ past the top or esc gives it back. On a narrow terminal the footer drops `(shift+tab to cycle)` before cutting anything, so `← for agents` stays whole.

### Standalone agent hub

Run `onlybash agents` to open the hub. Enter or Right opens the selected session, typing a task dispatches a session, and Esc exits an empty standalone hub. Ctrl+C clears the draft and asks for a second Ctrl+C to exit. Ctrl+J adds a line, Esc twice clears a draft, and Ctrl+Y restores it. Ctrl+F filters sessions, Ctrl+S switches between status and project groups, Alt+Up/Down jumps groups, and Alt+1 through Alt+9 opens a numbered row. Ctrl+T pins a row. Ctrl+X stops a running session, and a second Ctrl+X deletes the session on the daemon (any state; not the session you are in). A session that you open from it is [this terminal's conversation](#opening-another-session); `←` or `Ctrl+Z` returns to the hub. Use `--json` to print active sessions, `--json --all` to include completed sessions, and `--cwd PATH` to restrict the list to a directory and its descendants.

Use `onlybash stop <session_id>` or `onlybash kill <session_id>` to cancel the session’s active tasks and keep its conversation for `onlybash --resume <session_id>`. With no arguments, `onlybash stop` stops the per-user daemon.

`onlybash respawn <session_id>` restarts a session: one that was stopped is in the hub again and waits for a message; in one that is working, the turn is stopped and a new one goes on from the saved conversation, with the same flags and the session's permission mode. `onlybash respawn --all` does it for every session that is working. The sessions run in the daemon, so a new onlybash binary needs `onlybash restart` first. A session that goal-max drives is left alone.

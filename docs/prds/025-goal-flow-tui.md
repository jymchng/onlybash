# PRD-025: goal-flow in the TUI — `/goal-flow`, status line, Goals sheet, rows

Status: proposed · Wave 3 · Depends on: 024 · Enables: 027

## Problem

The workflow must be usable and legible where people work: the TUI. They
need to start it in one command, see at a glance which phase and goal it is
on, read and change the goal list, notice every plan change the model makes,
answer its questions, pause and resume it, and pick it up again from another
terminal or the agents hub. agenthicc shows plan updates as transcript rows
and the phase/attempt on its status line (017 §Surfaces); OnlyBash's visual
language is Claude Code's (`docs/tui.md`).

## Goal

A `/goal-flow` command family, a status-line segment, a Goals tab in the
info sheet, transcript rows for every `workflow.*`/`goal.*` event, and
consistent behaviour of Esc, typed messages, `/goal`, the hub and attach.

## Design

### 1. Commands

Builtin in `tui/slash.go` with hints:

| Command | Effect |
| --- | --- |
| `/goal-flow <intent>` | start a run on this session (`POST …/workflows`); hint `[<intent> \| status \| goals \| pause \| resume \| cancel \| add \| edit \| move \| skip \| postpone \| delete \| first]` |
| `/goal-flow` | open the info sheet on the Goals tab |
| `/goal-flow status` | one-line status in the transcript |
| `/goal-flow goals` | the list as a transcript block (for scrolling back / copying) |
| `/goal-flow pause` · `resume` · `cancel` | 023 §5 (cancel asks `Cancel the goal-flow? Goals stay listed. (y/n)`) |
| `/goal-flow add [@N] <text>` | insert at position N (1-based) or append |
| `/goal-flow edit <N> <text>` | edit a pending/postponed goal |
| `/goal-flow move <N> <M>` | reorder |
| `/goal-flow skip\|postpone\|delete <N> [reason]` · `first <N>` | 021 controls (`first` = bring forward); reason defaults to "by the person" |

`N` is the 1-based position shown in the sheet; the TUI resolves it to the
goal id with the revision it rendered, sends `If-Match`, and on `409` says
`The goal list changed (revision 9). Showing it again.` and refreshes the
sheet instead of guessing.

`/goal-flow` while a run is active with an intent is refused: `A goal-flow
is already running on this session (implement · goal 3 of 7). /goal-flow
cancel first.` `/goal <cond>` while a goal-flow is active is refused with
the same pointer; `/goal-flow` while a `/goal` is set asks to clear the goal
first. `/goal-flow @file`-style mentions in the intent work as in any
prompt (P89).

### 2. Starting

```
❯ /goal-flow add rate limiting to the public API
  ⎿  Goal-flow started · clarify
◆ Clarify
● I have a couple of questions first…
  [ask_user_question sheet]
  ⎿  Clarification recorded
◆ Decide goals
  ⎿  4 goals
     1. Add the limiter middleware
     2. Make the limits configurable
     3. Cover the limiter with table tests
     4. Document the limit settings
◆ Goal 1 of 4 · Implement · Add the limiter middleware
● …
```

Phase headers (`◆ <Phase>` or `◆ Goal i of n · <Phase> · <text>`) come from
`workflow.phase`; the turn's own rows (tools, thinking, answer) render as
for any turn, under the header.

### 3. Transcript rows for events

| Event | Row |
| --- | --- |
| `workflow.transition` implement→verify | `  ⎿  Implemented · 3 files` (files in ctrl+o detail) |
| verify false | `  ✗ Not satisfied yet · back to implementing (attempt 2)` + evidence first line, dim |
| `goal.verified` | `  ✔ Goal 1 of 4 verified (2 attempts)` |
| `goal.list_mutated` (model) | `◆ Plan updated · goal 5 of 5, added at the end` / `  ⎿  the current goal continues` (agenthicc's row) |
| `goal.list_mutated` (person) | `◆ Plan updated by you · …` |
| `goal.control_requested` | `  ⎿  Skip goal 3 requested · applied when this turn ends` + reason dim |
| `goal.plan_mutated` | `  ⎿  Goal 3 skipped · «reason»` / `postponed` / `moved first` / `deleted` |
| `goal.*_rejected` | `  ⎿  Plan change refused · skip goal 9 (goal_id_unknown)` in the error colour, folded like other errors |
| `workflow.phase_retry` | `⟳ implement · retry 2 of 5 · the turn ended before goal_implemented was called` |
| `workflow.paused` | `∷ Goal-flow paused · <reason> · /goal-flow resume` |
| `workflow.gave_up` | the question sheet (023 §4); if not asked: `✗ Goal-flow stopped · <reason>` |
| `workflow.completed` | `✔ Goal-flow complete (42m · 31 turns · 1.2M tokens) · 3 verified, 1 skipped` then the summary as an answer block and `Files: …` |

Rows obey the transcript block cache (PRD-001): each event is one
immutable block.

### 4. Status line

Flush right above the prompt, where `◎ /goal active (5s)` sits today:
`◆ goal-flow · implement · goal 3/7 · attempt 2/5 (12m)`; `paused` /
`checking` (verify) variants; `◆ goal-flow · driven in another terminal`
when the run is followed, not started, here. Hidden when no run is active.

### 5. Goals tab (info sheet)

```
 Goal-flow · implement · revision 9 · 12m · 410k tokens
 Intent: add rate limiting to the public API

 ✔ 1  Add the limiter middleware                    2 attempts
 ● 2  Make the limits configurable                  implementing
 ○ 3  Cover the limiter with table tests
 ◌ 4  Document the limit settings                   postponed
 ⊘ 5  Benchmark the limiter                         skipped · not needed
 ✕ 6  Migrate old config                            deleted

 ↑↓ select · enter details · a add · e edit · m move · s skip · p postpone · d delete · f first · esc close
```

Glyphs match `todo_rows.go` where they overlap (`✔`, `●`, `○`). Enter
opens a detail pane: full text, id, created by/at revision, attempts,
implementation summary, verification evidence, files, receipts for this
goal. Keys run the 020/021 person operations with a one-line reason prompt
where required. The tab refreshes on `goal.*` events.

### 6. Interaction rules

* **Esc** during a phase turn cancels that turn and pauses the run (023);
  the hint reads `esc to interrupt · goal-flow pauses`.
* **Typing** while a phase runs queues/steers as today (P79 queue, inbox);
  typing while paused resumes the run after the message (023 §5).
* **Questions** from CLARIFY or give-up use the existing questions sheet.
* **Agents hub**: a session with an active run shows `goal-flow · goal 3/7`
  in its row; attaching to it shows the status line and full history (events
  replay from the store, `agents_replay.go`).
* **Detach / background** (`ctrl+c ctrl+c` on a background session, `--bg`)
  leaves the run going in the daemon; nothing in the TUI drives it.
* **Resume** (`--resume`, `-c`) of a session with a paused run says
  `This session has a paused goal-flow (goal 3 of 7). /goal-flow resume to
  continue.`

## Public surface

Commands, rows and keys above, documented in `docs/tui.md`,
`docs/tui-reference.md`, the in-app `/help`, and a new guide
`docs/guides/goal-flow.md`.

## Tests

* `slash_test`: hints, refusal while active, `/goal` interplay.
* Render golden tests for every row and the Goals tab (plain and themed,
  80 and 120 columns).
* Model tests: `409` on a stale revision refreshes instead of applying;
  Esc pauses; typed message while paused resumes; hub row text.
* Live tmux run (027) with captures saved under `evidence/`.

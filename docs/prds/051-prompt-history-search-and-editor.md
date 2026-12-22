# PRD-051: Prompt history search, bounded history and compose in `$EDITOR`

Status: proposed · Wave: 3 · Depends on: — · Enables: —

## Problem

1. **No history search.** ↑/↓ step through up to 500 previous inputs of
   this project one at a time (`internal/tui/input_history.go:1-7`,
   `historyLimit` at `:21`). Finding a prompt from last week means pressing ↑
   dozens of times. Shells, and Claude Code, offer ctrl+r incremental
   reverse search; in OnlyBash ctrl+r is bound only inside the agents hub
   (rename, `internal/tui/agents_hub.go:606`) and is free in the main input.
2. **The history file grows forever and is read at start-up.**
   `appendInputHistory` appends one JSON line per submission for every
   project to `~/.onlybash/history.jsonl` (`input_history.go:62-79`) and
   nothing trims it. `tui.New` calls `loadInputHistory` synchronously
   (`app.go:322`), which JSON-decodes *every line of every project* to keep
   the last 500 of this one (`input_history.go:33-59`). Start-up cost grows
   with total lifetime usage, on the path to the first frame.
3. **Long prompts are awkward to compose.** The input is a single text area;
   multi-paragraph prompts, pasted logs with edits, or carefully written
   specs are easier in a real editor. `$EDITOR` is only used for memory
   files (`internal/tui/memory.go:120-130`). Claude Code binds ctrl+g to
   "edit prompt in external editor".

## Goal

Any earlier prompt is a few keystrokes away; history never slows start-up;
a prompt can be written in the person's editor and come back into the input.

## Non-goals

- Sharing history between machines.
- Fuzzy search across *transcripts* (that is PRD-034 within a conversation).
- Changing what is recorded (prompts, slash commands, `!` shell lines).

## Design

1. **ctrl+r reverse search.** In the main input, ctrl+r opens an inline
   search line above the prompt: `(reverse-i-search)'query': match`. Typing
   narrows (case-insensitive substring, newest first, matched text
   highlighted); ctrl+r again steps to the next older match; enter accepts
   into the input (not submitted, so it can be edited); esc or ctrl+g
   cancels and restores the draft; tab toggles "this project / all
   projects". It is a remappable action `history-search` in
   `keybindings.json` (`internal/tui/keybindings.go:16-30`). The help sheet
   and `docs/tui.md` list it.
2. **Bounded file.** On append, if the file exceeds
   `ONLYBASH_HISTORY_MAX_BYTES` (default 4 MiB), it is compacted in the
   background: keep the newest 1,000 entries per project and the newest
   10,000 overall, written to a temp file and renamed (atomic; concurrent
   TUIs that append during compaction are handled by re-reading the tail
   after the rename and appending anything newer, under a lock file).
3. **Fast, off-path load.** Read the file backwards in 64 KiB blocks,
   decoding only lines whose `"project":` field matches (a cheap byte
   check before `json.Unmarshal`), stopping once 500 entries (search: 5,000)
   are collected. Load in a `tea.Cmd`; ↑ before it finishes waits for it
   (the first frame does not).
4. **ctrl+g: edit in `$EDITOR`.** Writes the current input to a temp file
   (`.md`), suspends the TUI with `tea.ExecProcess` (as `memory.go` does),
   runs `$VISUAL`, then `$EDITOR`, then `vi`/`notepad`; on exit the file's
   content replaces the input (trailing newline trimmed). An unchanged or
   empty file restores the previous input. Remappable as `external-editor`.
   In the cancel path of reverse search, ctrl+g keeps its shell meaning
   (cancel); elsewhere it opens the editor.

## Alternatives

- **Fuzzy history picker overlay** (like the conversation picker). Heavier
  UI; the reverse-i-search line is the convention people already know. Can
  be added later behind the same action.
- **SQLite for history.** A new dependency for a few thousand lines.

## Compatibility

`history.jsonl` keeps its format; compaction only drops old lines. Existing
↑/↓ behaviour is unchanged. ctrl+r in the hub keeps renaming; ctrl+g was
unbound in the main input.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S51-1 | ctrl+r, type `deploy`: newest matching entry shown; ctrl+r steps older; enter puts it in the input unsubmitted; esc restores the draft | `internal/tui/history_search_test.go` |
| S51-2 | tab toggles project/all scope | same |
| S51-3 | 50 MB synthetic history across 200 projects: load of the current project's 500 newest ≤ 20 ms and does not block `New` | `internal/tui/input_history_test.go` |
| S51-4 | Compaction keeps the newest N per project and overall, is atomic, and preserves entries appended concurrently by a second writer | same |
| S51-5 | ctrl+g with `EDITOR` set to a script that appends a line: the input gains that line; with an editor that exits non-zero, the input is unchanged | `internal/tui/editor_test.go` |
| S51-6 | `keybindings.json` can remap `history-search` and `external-editor` | `internal/tui/keybindings_test.go` |

## Acceptance

- S51-3 budget met; start-up time unchanged by history size (benchmark with
  1 MB vs 50 MB files within 5 %).
- Live tmux capture of ctrl+r and ctrl+g in `evidence/`; findings about
  Claude Code's equivalents recorded under `research/claude-code-agent-ux/`
  per `AGENTS.md`.

## Rollout

One PR in `internal/tui`. Document the keys in `docs/tui.md` and
`docs/tui-reference.md`, the variable in `docs/env-vars.md`.

## Implementation notes (wave 3)

- ctrl+r search (`history_search.go`), ctrl+g editor (`external_editor.go`),
  both remappable (`history-search`, `external-editor`) and listed in `?`.
- Loading reads the file backwards in 256 KiB blocks and finds the project's
  lines with `bytes.Index`: 52 MB / 400,000 entries over 200 projects,
  **1.14 s / 64 MB / 1.2 M allocs → 55 ms / 18 MB / 1,514 allocs**
  (`BenchmarkHistoryLoad50MB` vs `BenchmarkHistoryLoad50MBLegacy`). It stays
  on the start-up path, since compaction keeps the file near 4 MiB, where
  the load takes a few milliseconds.
- Compaction (`compactHistory`) runs after an append once the file passes
  `ONLYBASH_HISTORY_MAX_BYTES`, under an exclusive lock file, writing a temp
  file and renaming it, and carries over lines appended meanwhile
  (`TestCompactHistory`).
- Tests: `TestHistorySearch`, `TestHistoryLoadBackward`, `TestApplyExternalEdit`,
  `TestEditorCommand`. No tmux capture yet.

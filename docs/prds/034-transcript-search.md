# PRD-034: Search the transcript

Status: proposed · Wave: 2 · Depends on: 001, 006 · Enables: —

## Problem

A long conversation can only be navigated by scrolling.

- The transcript is rendered as a flat list of display lines
  (`conversationLines`, `internal/tui/render_cache.go:319-340`) and the
  viewport is a slice of it selected by `m.scroll` (`bodyView`,
  `internal/tui/app.go:2316-2357`). Movement is one line (`↑`/`↓`), one wheel
  notch (`scrollBy`, `:2794-2796`; `scrollLines = 3`, `:2790`) or one page
  (`page`, `:2825-2831`).
- There is no way to find a string in the conversation. Search exists in the
  agents hub (`overlayState.searching`/`query`,
  `agents_hub.go:37-38`, `:422-452`), the skills panel
  (`skills_panel.go:38`, `:110`) and the permissions sheet
  (`permissions_sheet.go:130`) only. The main model has no search state, and
  `keyActions` (`keybindings.go:17-29`) has no search action.
- The information needed to jump is already there: the flat line index and the
  scroll arithmetic. What is missing is a query, a match list and a jump.

## Goal

`ctrl+f` opens an incremental search over the visible conversation:

1. typing filters as you type, case-insensitively;
2. matches are counted and the current one is highlighted in the viewport;
3. `enter`, `n` and `N` jump between matches, centring the match;
4. `esc` closes and returns to where you were;
5. the render cache is never mutated, and highlighting costs only the
   viewport, not the transcript.

## Non-goals

- Searching across sessions or the store (the hub and `onlybash logs` cover
  that).
- Regular expressions. Plain substring with case folding is predictable; a
  leading `/` could mean a regex later.
- Changing what is stored in `history` or how it is rendered without a search.

## Design

### 1. State

```go
// searchState is the transcript search (ctrl+f).
type searchState struct {
    active  bool
    query   string
    matches []int // line indexes into conversationLines()
    sel     int   // index into matches
    saved   int   // m.scroll to restore on esc
}
```

It lives behind a pointer (`m.find *searchState`) like the other rarely-used
structures PRD-006 moved, so `model` stays small.

### 2. Keys and prompt

- `ctrl+f` opens it (a new `"search"` action in `keyActions`, so
  `keybindings.json` can remap it). The composer keeps its draft; the prompt
  line shows `⌕ ` and the query, with `3/17` on the right.
- Typing edits the query. `enter` jumps to the first match at or after the top
  of the viewport (wrapping to the first) and closes the prompt but keeps the
  match list, so `n`/`N` still work. `n`/`N` (and `ctrl+n`/`ctrl+p`) move
  between matches. `esc` closes search entirely and restores the scroll saved
  when `ctrl+f` was pressed.
- The same state serves the main conversation and a viewed agent transcript:
  matching uses the same lines `bodyView` draws (`agentViewSpaced` when
  `m.viewKey != ""`).

### 3. Matching

- Source: `conversationLines()` plus the live tail (`hasTail`, `:275-277`),
  i.e. exactly the lines on screen.
- Match: case-insensitive substring using `strings.EqualFold` per rune, so
  non-ASCII case pairs work; the query is matched against `stripANSI(line)`
  so styled text is found as it reads.
- Recompute on query change and when the line count changes (a streaming
  answer). Matching 10k lines is well under a millisecond; for transcripts
  over 100k lines the recompute is debounced by 30 ms, reusing the existing
  `tea.Tick` pattern.
- Matches are line indexes only; the cached `[]string` is never modified
  (`render_cache.go:317-318` says it may alias the cache).

### 4. Jump and highlight

- `scroll = clamp(len(lines) - i - avail/2, 0, maxScroll())` centres match
  line `i` (from `end := len(lines) - m.scroll`, `app.go:2336-2346`).
- Highlight is applied to the visible window only, while joining
  `lines[start:end]` in `bodyView`: the current match line gets the accent
  background, other matches a subtle one, and the query line shows
  `⌕ query · 3/17`. ANSI styling inside the line is preserved by styling the
  whole line, not a byte range (substring highlight over ANSI text is a
  follow-up using the existing `stripANSI`/width helpers).

### 5. `/search <text>`

A slash command that opens the same state with the query filled, for
discoverability and for people who do not know the key. It is listed in the
help sheet with the other commands.

## Alternatives

- **Pipe the transcript to `less`**: loses the live viewport and the app's
  styling.
- **Search the history blocks instead of display lines**: matches would not
  map to a scroll offset when a block wraps.
- **Highlight every match in the full line list**: allocates and re-renders
  the whole transcript per keystroke, the cost PRD-001 removed.

## Compatibility

A new key with no existing binding in the main model (`ctrl+f` is only used
inside the hub), a new action name, and a new slash command. Nothing changes
for a user who never presses it.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S34-1 | Matches are found across wrapped lines and in styled text; case folding works for ASCII and a non-ASCII pair | `internal/tui/search_test.go` |
| S34-2 | `n`/`N` wrap; `enter` centres the match and clamps at both ends | same |
| S34-3 | `esc` restores the previous scroll and clears the prompt | same |
| S34-4 | No match shows `0/0` and does not move the viewport | same |
| S34-5 | A streaming answer that grows keeps the match list valid (recomputed, current match by line content) | same |
| S34-6 | After a search View, the cached flat lines are unchanged (compare before/after slices) | `render_cache_test.go` |
| S34-7 | `keybindings.json` can remap `search` and disable it with `"none"` | new `internal/tui/keybindings_test.go` |

## Acceptance

- `BenchmarkView1000` with an active query stays within 2× the current budget
  (`TestPerformanceBudgetView`: ≤ 4,000 allocs/op, ≤ 16 ms/op) because only
  the viewport is highlighted.
- Matching 100k lines takes < 50 ms (benchmark `BenchmarkSearchMatch100k`).
- A live `tmux` capture shows a query with several matches, `n` jumping, and
  `esc` restoring the view; saved in `evidence/`.
- `go test -race ./internal/tui` passes.

## Rollout

One PR in `internal/tui` plus a `docs/tui.md` section and a line in the help
sheet. No server or store change.

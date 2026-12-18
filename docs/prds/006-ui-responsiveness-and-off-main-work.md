# PRD-006: Off-main-thread work, style cache and a leaner TUI model

Status: implemented · Depends on: 001 · Enables: 007

## Problem

Remaining responsiveness costs around the render pipeline:

1. **Synchronous filesystem walks in `Update`.** `agentsLoadedMsg` calls
   `workspaceFiles(m.opts.Workspace, 200)` (a `filepath.WalkDir` up to 200
   files) and `workspaceRepos(...)` (`os.ReadDir` + stat `.git` up parents)
   on the UI goroutine (`app.go:1089-1093`, `mention.go:207-344`). The
   comment says it is bounded "so a large tree cannot stall the UI", but it
   runs inline in `Update`. `loadMentionSources` is fetched once at start;
   any refresh stalls input and drawing.
2. **Style construction on every render.** 20 non-test `newStyles(...)`
   calls (`render.go:167,274,305,316,333,413,479,498,545,709,795`,
   `shell.go:139,156`, `todo_rows.go:61`, `tool_rows.go:120`, plus
   `app.go:236,2155`, `theme.go:79`, `agents_view.go:364`). Each rebuilds
   lipgloss styles from the active theme, including inside `RenderAssistant`,
   `RenderTool`, etc. For styled output every block render pays this cost;
   for plain it allocates no-op styles.
3. **Model copy cost.** `model` is 12,608 bytes (`textinput.Model` is 5,184;
   `Options` is 752): every `Update` and `View` copies the whole struct by
   value, and each `m.update` returns another copy. Multi-rune key bursts
   recurse through `Update` once per rune (`app.go:339-351`), doing N copies
   and N command batches.
4. **Dead/duplicated work.** `refreshAgents`/`agentsRefreshedMsg`
   (`app.go:322-335`) is unused; `RenderHeader` calls `os.Getwd` when
   `Workspace` is empty; `spaceBlocks` is applied twice for agent views
   (`agents_view.go:143` then `bodyView:2044`).

## Design

1. **Move workspace scans off the UI goroutine (or precompute).**
   - Compute `files` and `repos` inside `loadMentionSources`'s command
     goroutine (it is already a `tea.Cmd`) and include them in
     `agentsLoadedMsg`; `Update` only assigns the slices.
   - Refresh on `/add-dir` (already triggers reload) and when the workspace
     mtime changes on focus; never on the hot path.
   - Add a test with a counting/instrumented walker asserting the walk runs
     in the command goroutine, not in `Update`.

2. **Cache styles per (plain, theme generation, prompt colour).**
   - Replace `newStyles(o.Plain)` calls in renderers with `stylesFor(o)` that
     reads a cached `styles` from a package-level immutable cache keyed by
     the active theme index and plain flag (theme changes bump an atomic
     generation; `SetTheme` already does). Renderers get the `styles`
     passed in where practical, or call the cached accessor (no per-call
     lipgloss construction).
   - Keep `RenderHeader` from calling `os.Getwd` when `o.Workspace == ""`:
     use `o.Workspace` or a cached value passed by the caller (plain mode
     output unchanged in tests because tests set Workspace; verify
     `TestRenderHeaderPlain` and add a test with empty Workspace from a
     temp dir).

3. **Shrink the value-copied state.**
   - Move rarely-used, large mutable maps/slices behind pointer fields
     (e.g. `*sessionTotals`, `*historyState`) so `model` drops below ~4 KB;
     or hold the `textinput.Model` behind a pointer (`*textinput.Model`) if
     the value semantics can be preserved in tests. `model` is a Bubble Tea
     value; reducing the copy to a pointer-heavy small struct cuts per-key
     copy cost.
   - Collapse multi-rune `KeyMsg` bursts into a single text insertion when
     they arrive as `Type == KeyRunes`: update the input once with the full
     rune slice (bubbletea's `textinput` handles a rune slice), preserving
     keybindings only for the single-key path (a multi-rune burst cannot
     match named keys except literal words that were the bug in `app.go:339`;
     handle by checking for a whole-burst binding first, then inserting as
     text in one Update). Keep the existing regression test that typed
     "end"/"up"/"enter" must insert text, not trigger bindings.
   - Remove `refreshAgents`/`agentsRefreshedMsg` (dead code) or wire it to
     PRD-002's push events.

4. **Single separator pass.** After PRD-001, ensure agent views and main
   both go through the same block join; delete the duplicate `spaceBlocks`
   in `agentViewBody`.

## Non-goals

No visual change; no new dependency.

## Acceptance

- `Update` with `agentsLoadedMsg` does not walk the filesystem (test with
  a slow/large temp tree: `Update` returns in < 1 ms; the command goroutine
  does the walk).
- Renderer benchmarks show no `newStyles`/lipgloss construction in the hot
  path (profile or allocation count: `View` allocs drop by the style
  construction share; specifically `RenderAssistant`/`RenderTool` allocate
  0 styles).
- Burst paste of 20 runes triggers one `Update`/`View` cycle and inserts the
  exact text; existing key-binding tests pass.
- `unsafe.Sizeof(model{})` reduced (target ≤ 8 KB; record before/after).
- Existing TUI tests green; `go vet`/`gofmt` clean.

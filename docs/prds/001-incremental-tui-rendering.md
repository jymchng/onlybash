# PRD-001: Incremental, cached transcript rendering

Status: implemented · Depends on: — · Enables: 006, 007

## Problem

`model.View()` rebuilds the entire transcript string from `m.history` on
every Bubble Tea message (`conversationBody`, `app.go:1989-2018`): join,
header replace, tool-group / agent-row / error marker expansion, `spaceBlocks`
(every line split and ANSI-stripped twice), then split into lines again for
windowing (`bodyView`, `app.go:2041-2075`). While scrolled, `Update` adds
two more full renders (`bodyLines` before and after, `app.go:352-368`).
Measured: 50 blocks → 9–18 ms/View; 200 → 41–53 ms; 1,000 → 161–220 ms,
9.8 MB allocated per frame; scrolled animation ticks cost 11–371 ms. Bubble
Tea calls `View()` after every message, so typing, scrolling and spinner
frames all pay this cost.

## Goal

`View()` cost independent of transcript length: O(visible lines +
changed blocks). Target: < 2 ms per frame and < 100 KB allocated at 1,000
blocks, 120x40, plain and themed.

## Design

1. **Block store with stable sequence numbers.** Keep `m.history` as the
   logical list, but introduce a `rendered` cache:

   ```go
   type renderedBlock struct {
       seq     uint64 // monotonic mutation counter
       text    string // final ANSI string, without leading separator
       // markers that depend on view-time state
       liveFn  func(m model) string // optional, for dynamic blocks
   }
   ```

   Each history mutation (append, replace, truncate, reset) bumps
   `m.histSeq`; a block rendered from an immutable string caches `text` keyed
   by `(seq, contentWidth, m.expandTools, theme generation, plain)`. The 82
   `m.history =` sites collapse into helpers (`appendHistory`, `setHistory`,
   `replaceHistory`) that append to the cache.

2. **Render blocks, not the joined transcript.** Move marker expansion from
   the joined string into block production:
   - tool groups: the group row is a block whose cached rendering is
     invalidated only when its group changes (or `expandTools` toggles);
   - error markers: `renderError` returns a block; invalidation on
     `expandedErrs` change or width;
   - agent rows: blocks with a view-time renderer, re-rendered only when the
     row or width changes (they are few);
   - `spaceBlocks`: pure separator rule between blocks; apply at join time
     over cached block texts (one `HasPrefix` on the first line), not over
     the whole joined body. Rendered block text ends without the separator.

3. **Line index instead of re-splitting.** Maintain a lazily built
   `[]blockSpan{block, startLine, lineCount}` for the joined result, rebuilt
   only when a block or width changes. `bodyView` slices visible rows from
   the span index; `bodyLines()` reads the cached total. `Update`'s scroll
   adjustment then costs O(changed blocks), not two full renders.

4. **Answer tail without full re-wrap.** `m.answer` (streaming text) is
   rendered separately as a tail block; on `model.delta` only the tail block
   is invalidated. `flushAnswer` freezes it into the history.

5. **Bounded cache.** Keep the cache at most 2× history length; drop entries
   when history is truncated (`ctrl+l`, resume, rewind) via the same
   mutation helpers. Cache stores already-styled strings, so themed and
   plain modes use separate entries invalidated on theme change
   (`newStyles`/`/theme` bumps a style generation).

## Public surface

None. No HTTP/event format change. Optional internal helper:
`model.setHistory([]string)` used by tests.

## Compatibility and parity

Output must be byte-identical to today for every existing TUI test (full
`go test ./internal/tui` suite, including golden `render_test.go` and
`agents_replay_test.go`). The agent replay uses the same renderer
(`newAgentReplay` / `conversationBody`); it must use the same cached path so
both main and agent views stay identical.

## Risks

- Caching styled strings when width changes: key includes width and style
  generation.
- Dynamic blocks (agent rows, answers, queue block, goal notes) must declare
  invalidation; default to conservative uncached rendering for those.
- Tests construct `model` literals and mutate `m.history` directly; helpers
  must keep direct assignment working (cache detects length/sequence drift,
  or tests are updated).

## Acceptance

- `BenchmarkView` at 1,000 blocks: < 2 ms/op, < 100 KB/op (from 161–220 ms,
  9.8 MB).
- `BenchmarkScrolledUpdate` at 1,000 blocks: < 5 ms/op (from 290–371 ms).
- Typing at 1,000 blocks (Update + View) < 3 ms/op.
- Byte-identical screen output across the existing TUI test suite.
- New unit tests: cache invalidation on append, edit, truncate, width
  change, theme toggle, `expandTools`, error expand/collapse, agent row
  finish.

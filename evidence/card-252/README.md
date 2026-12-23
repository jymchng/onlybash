# Card #252: the conversation wraps again when the window changes

Captures of the real program in tmux with a stand-in model (no network).
`.txt` is the plain screen, `.ansi` has the colours (`cat` it).

- `before/`: commit 52fd88a, without this change.
- `after/`: this branch.

Typed at 100x44: `para w0 … w25` (the model answers with a paragraph, a list
item and a long path), then `run: echo w0 … w25; echo w0 … w25 >&2; exit 3` (a
failing command). Then the window was resized, and `/autocompact` was opened.

| File | Shows |
|---|---|
| `01-drawn-at-100` | the conversation as drawn at 100 columns |
| `02-made-60-wide` | the same after a resize to 60. Before: every line is cut at the edge and its rest is lost, the long path at 100 columns too. After: all of it wraps, and the row of the command ends in "…" |
| `03-100-again` (after) | back at 100 columns: the same as 01 |
| `04-auto-compact-panel-at-60` | the panel at 60 columns. Before: its last stop, 1m, is lost. After: the track goes on in a second row |

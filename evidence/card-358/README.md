# Card #358: a default budget, a warning, and spending of all days

Before: dev at `fca46557`. After: this branch. 2026-12-24, tmux, 100 columns
(files with `60-columns`: 60), a local stand-in as the model that says each reply
used a million tokens, priced at $1. `.ansi` files have the colours.

After: settings `"defaultSessionBudgetUsd": 2.4`. Before: no such setting. Typed:
`Hello one`, `Hello two`, `Hello three`, `Hello four`, then `/usage`, then `a`.
The spending of earlier days is made up, in `spending.jsonl`.

| Files | What they show |
|---|---|
| 01, 02, 03 | The four turns. After: a warning at $2.00, the third turn goes beyond $2.40 and fails, the fourth is refused without asking the model |
| 04, 08, 05 | `/usage`, 7 days. After: bars, the key `a`, and the failed turn is in the session's cost |
| 06, 07 | `a`: all days, by month |

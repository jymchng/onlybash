# Card 356: overloaded provider, too long conversation

Screens of the real program in tmux, with a stand-in model on this machine:
`big-1` and `small-1`. `before` is dev (fca46557), `after` this branch, each
at 100 and 60 columns. `ONLYBASH_MAX_RETRIES=2`, so three attempts. Screens 1
to 3, 6 and 7 ran with `--fallback-model small-1`.

| Screen | What the stand-in does | Before | After |
|---|---|---|---|
| 01 | `big-1` answers 503 with `Retry-After: 3` | the wait is shown | the same |
| 02 | `small-1` answers | nothing says that another model did | a line says so |
| 03 | the conversation is opened again | nothing | the same line |
| 04 | 400 in Google's words for a prompt that is too long | the turn fails | summarised, asked again, answered |
| 05 | the same, also after the summary | the turn fails, no summary | fails, and says the limit and what was tried |
| 06 | no model answers | | the turn ends with the reason of each |
| 07 | `big-1` answers 429 with `Retry-After: 2` until the retries end | | `small-1` answers, and a line says so |

The token counts of the stand-in are made up: it always says 100.

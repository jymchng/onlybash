# A model left because of its rate limit (card 390)

Since card 414 a rate limit no longer changes the model: see [card-414](../card-414/README.md).

The built program of this branch in tmux, with a stand-in model server on this
machine: `limited-1` answers every request with HTTP 429, `small-1` is the
`fallbackModel`. Typed: `hello`. The project folder is shortened in the files.

| File | What it shows |
| --- | --- |
| `01-before-live-100` | before: "because limited-1 is not available" |
| `02-after-live-100`, `03-after-live-60` | now: "because limited-1 is rate limited", 100 and 60 columns |
| `04-after-reopened-100`, `05-after-reopened-60` | the same line when the conversation is opened again with `-c` |
| `06-after-print.txt` | `onlybash -p hello`: the line is on stderr |

`.txt` is the screen as read, `.ansi` has the colours (`cat` it).

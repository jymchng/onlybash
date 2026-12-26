# Work goes on when a long rate limit ends (card #429)

The real binary in tmux with a local stand-in for the ChatGPT Responses API that
answers HTTP 429 `usage_limit_reached` with `resets_in_seconds`; a throwaway home, no
network. Built from this branch (`dev` at e4555ef0 plus the change).

| Folder | Typed | Shows |
| --- | --- | --- |
| `100`, `60` (columns) | `a task with a short limit` (25 s), nothing more | `01` the wait, `02` the conversation went on by itself, 28 s after the prompt |
| | `a task with a long limit` (2 h), then Esc | `03` the wait, `04` cancelled |
| | `/config`, `usage limit` | `05` the switch |
| `ended` | `a task with a long limit`, `/model standin-2`, Enter | `01` the wait is over |
| | `another long limit`, `hello` | `02` the prompt was sent, the wait is over |
| `slept` | `a task with a short limit`; the window's process stopped (SIGSTOP) for 32 s | `01` it asks for Enter; nothing was sent in the 12 s after |
| | Enter | `02` it went on |

`slept` is a build in which 25 seconds count as the long sleep instead of 30 minutes;
the 30 minutes are in `internal/tui/limit_wait_test.go`. `-p` with the long limit
ended at once with the error and exit code 1.

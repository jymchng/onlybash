# Card #458, first part: the question about a command, and what a wait says

The program of this branch in tmux, 100 and 60 columns, with a stand-in model on this
machine (no key, no network). `.txt` is the screen, `.ansi` the same with colours.

| Files | What was typed | What they show |
| --- | --- | --- |
| `question-01` | shift+tab (manual mode), `run: mkdir one` | the question with `Yes, and switch to auto mode` before "No" |
| `question-02` | ↓ three times | it is selected |
| `question-03` | Enter | the command ran, the footer says auto mode |
| `question-04` | `run: mkdir two` | it runs without a question |
| `retry-01` | `refuse 529` | `attempt 3/10`, and the host to ask |
| `retry-02` | `refuse 429` (Retry-After 5) | the same count for a rate limit |
| `retry-03` | a limit of two hours (Retry-After 7200) | how long the provider asks to wait, without the name of a variable |

Before: `Rate limited · retrying in 8s (3/10)`, and `… standin says: Slow down (the provider
asked to retry after 2h0m0s, more than ONLYBASH_MAX_RETRY_WAIT_MS allows)`.

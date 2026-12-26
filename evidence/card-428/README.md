# A final ChatGPT error is reported at once (card #428)

The real binary in tmux, 100x30 and 60x30, with a local stand-in for the ChatGPT
Responses API, a throwaway home and no network. `before-*` is `dev` at 2c29ece9,
`after-*` is that commit with this change. Typed, one after the other:

| Typed | The stand-in answers | Requests before | Requests after |
| --- | --- | --- | --- |
| `read the bad file` | a stream with `invalid_request_error`, "The download of the file timed out." | 4 in 6 s, and still trying | 1 |
| `ask at the plan limit` | HTTP 429 `usage_limit_reached` | 4 in 6 s, and still trying | 1 |
| `ask the slow server` | a stream with `request_timeout`, then an answer | 2 | 2 |

`01` and `02` show the screen 6 s after Enter (before, Esc then stopped the turn),
`03` the time-out that is tried again, `after-100/04` the same window at 60 columns.
The request counts are those of the 100-column run.

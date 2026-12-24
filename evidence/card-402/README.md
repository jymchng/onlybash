# Card 402: what a script reads from `onlybash -p`

Runs of the built program in tmux against a stand-in model, at 100 and 60
columns, before (v0.8.168) and after the change. `.ansi` has the colours: `cat` it.

| Files | Command | Before | After |
| --- | --- | --- | --- |
| `*-1-init-*` | the init line, with one MCP server that cannot start and one entry that is none | no servers, tools, agents or plugins | they are named, and so is what failed |
| `*-2-refused-call-*` | `rm main.go` in manual mode, where nobody can be asked | nothing says that the call was refused; the result looks like a success | a `permission_denied` line, and the call in `permission_denials` |
| `*-3-retry-and-no-price-*` | a rate limited model, then a fallback model without a known price | no word about the wait; `total_cost_usd` is 0 | two `api_retry` lines; `total_cost_usd` is `null` |

# Card #529: what refusals teach, and what had been read by tests only

`scripts/drive.sh BINARY OUT WHAT` runs a program in tmux, 100 and 60 columns wide, with a home of its own, the
stand-in model `sim.py` and the MCP servers of `notes.py`; `WHAT` is `learned`, `limit`, `summary` or `walk`.
No request went to a real model. `before` is 0.8.190.

## `learned`

The stand-in refuses replies of more than 16,384 tokens in OpenAI's words, says once in OpenRouter's that the credit is
enough for 5,123, and takes no pictures. `requests.txt` is what it was asked for:

| | before | after |
|---|---|---|
| after "can only afford 5123" | asks for 5,123 from then on | asks for 16,384 again |
| what the person sees | nothing | a line for each, with the time until which it counts |

`old-code.txt`: the tests of `output_limit_test.go` on the code before this card.

## `walk`

Read by tests only in card #520, here once in the built program:

| | |
|---|---|
| `hook.missed` | `walk/hook-missed.txt`: `-p` says for both hooks of the administrator that the run goes on without them. `walk-100/hook-missed.txt`: the window said nothing, which is repaired in a pull request of its own |
| `/skill-doctor` | `walk-100/skill-doctor.txt`, `walk-60/skill-doctor.txt` |
| the end of the budget | `walk/budget.txt`: `error_max_budget_usd`, `budget_exhausted`, exit 1 after the second request; `walk/budget-text.txt` the same as text |
| a forked skill that is waited for | `walk/fork.txt`: the answer of the subagent is in the turn, after 5 s; `walk-100/fork-waits.txt`, `fork-done.txt` |
| a server over `sse` and one over `ws` | `walk/mcp-sse.txt`, `mcp-ws.txt`, `mcp-list.txt`, `walk-100/mcp.txt`; `walk/server.txt` is what the server saw. `notes.py` writes both protocols by hand |

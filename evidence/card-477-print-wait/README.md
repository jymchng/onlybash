# An end for the wait of `-p` (card #477, P128)

Taken with `tm.sh` and a stand-in model that starts a subagent in the background and answers; no network, no key. The steps are in `walk.sh`.

- `01`: the subagent sleeps for 97 seconds and the limit is 8: what waits is named after 5 seconds, what was stopped after 8, and the exit code is that of the answer.
- `02`: `stopped_background_tasks` in the JSON result.
- `03`: with the 10 minutes of the default the run waits, and answers with what the subagent found.
- `04`: no command of the stopped subagents goes on.

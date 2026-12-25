# Do calls by name succeed as often as calls to tools sent whole?

Yes, in this measurement. A real model (gpt-6-luna behind a gateway) solved 36 of 36 tasks each way, so
`ENABLE_TOOL_SEARCH` now has Claude Code's default, `true`. [PLAN.md](PLAN.md), with the rule for the decision,
was committed before the first request. Step 1, on 25 December 2026, was enough; step 2 was not needed.

| Server | Tools sent | Runs | Right tool | Valid at the first try | Solved | Requests | Input tokens | Seconds |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| files | whole | 12 | 12 | 12 | 12 | 2.8 | 39,184 | 6.0 |
| files | by name | 12 | 12 | 12 | 12 | 4.0 | 22,558 | 7.1 |
| github | whole | 12 | 12 | 12 | 12 | 2.0 | 27,496 | 4.5 |
| github | by name | 12 | 12 | 12 | 12 | 3.1 | 16,881 | 5.8 |
| browser | whole | 12 | 12 | 12 | 12 | 3.0 | 41,524 | 6.0 |
| browser | by name | 12 | 12 | **3** | 12 | 5.3 | 32,039 | 8.9 |
| all | whole | 36 | 36 | 36 | 36 | 2.6 | 36,068 | 5.5 |
| all | by name | 36 | 36 | **27** | 36 | 4.1 | 23,826 | 7.3 |

Requests, tokens and seconds are the mean of a run. [runs.csv](runs.csv) has every run.

**What goes wrong by name.** Three of the browser tasks failed at the first try in all three rounds: the model called
`browser_fill_form`, `browser_select_option` and `browser_network_requests` without reading their schemas and
guessed the arguments. OnlyBash checks them, does not call the server, and answers with the schema; the second try was
right each time. So the cost is one more request, not a failed task.

**Limits**

- The tasks are short, and both ways solved all of them. The measurement would show a large difference, not a small one, and it says
  nothing about long tasks.
- One model. Another may guess more or less often.
- The servers are stand-ins with the real tool lists. Their pages and errors are simpler than the real ones.
- The gateway caches no prompts. Where a provider does, the tools sent whole cost less than these tokens suggest.
- In the fifth column a task counts as valid when the first call to one of its right tools was. Other calls
  that failed are in the column `errors` of `runs.csv`.

To run it again: `run.py`, `tasks.py` and `servers.py`, with the built program as `ob` beside them and the servers' answers to
`tools/list` as `lists/files.json`, `lists/github.json` and `lists/browser.json`.

The folders `100` and `60` have the screens of the built program in tmux at those widths, with a stand-in model: `/context all`
with the three servers and nothing set, and `/code-review --stack` on the default branch.

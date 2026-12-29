# Card #526: what OnlyBash says of cost, tokens, context and limits

`scripts/bill.py` is a stand-in provider that keeps a bill of its own, in Anthropic's shape and in OpenAI's.
Before: the released v0.8.213. After: this branch (the one-hour price came with #970, the rest with #980).

## Bill against screen

| Work | Anthropic: bill | before | after | OpenAI: bill | before | after |
| --- | --- | --- | --- | --- | --- | --- |
| `-p`, one turn, reasoning tokens | $0.0453 | same | same | $0.0382 | same | same |
| cache kept for an hour | $0.0686 | **$0.0452** | same | – | | |
| a stream cut off, asked again | $0.0483 | same | same | $0.0415 | $0.0102 (1) | $0.0102 (1) |
| 529, asked again | $0.0453 | same | same | $0.0382 | same | same |
| auto mode's judge | $0.0516 | same | same | $0.0426 | same | same |
| hooks of the types prompt and agent | $0.0730 | same | same | $0.0622 | same | same |
| a background subagent | $0.0884 | same | same | $0.0664 | same | same |
| a workflow with three agents | $0.1301 | same | same | $0.1034 | same | same |
| two web searches of the provider | $0.0627 | same, but 0 searches | same, 2 searches | – | | |
| automatic compaction | $0.7468 | same | same | $0.6036 | same | same |
| terminal: title, `/btw`, `/recap`, subagent, `/goal`, `/compact`: `/usage` and status line | $0.1840 | **$0.0852** | same | $0.1600 | **$0.0763** (2) | same |

"Same" is to the last digit, for `total_cost_usd`, `modelUsage` and `onlybash usage` alike.
(1) An OpenAI-shaped provider names no tokens before the end of an answer, so nobody can count an answer that broke
off. docs/configuration.md says so. (2) Taken with a build of the branch for 0.8.214; bill $0.1597.

`print-*.txt`, `screen-*.txt` (100 columns, OpenAI at 60), `resume-after.txt` (a conversation opened again: the cost
from before is there; `resume-before.txt`: it began at $0 again).

## Budget of $0.40, three agents beside the turn

| | Bill before | Bill after | Dearest request |
| --- | --- | --- | --- |
| `--max-budget-usd`, subagents | $0.4872 | $0.4067 | $0.06 |
| `defaultSessionBudgetUsd`, subagents | $0.4834 | $0.4051 | $0.06 |
| `--max-budget-usd`, workflow | $0.4930 | $0.4140 | $0.07 |
| `defaultSessionBudgetUsd`, workflow | $0.4909 | $0.4124 | $0.07 |

Before, each agent had a request under way when the budget was used up, and all were billed. Taken with
the one gate that is left, `internal/runtime/budget_gate.go` of card #532. OpenAI's shape: at most $0.0232 beyond, with
a dearest request of $0.05 (`budget-openai-after.txt`; before was not taken).

## Every place that says a number

| Place | What it counts | Can it disagree with another? |
| --- | --- | --- |
| Line after a turn (`✻ … · N tokens · $`) | that turn's own replies; tokens without the prompt cache | with `/usage`, which has the agents: tui.md says it |
| Footer, `/context` | the context as the provider counted it with the last answer, its parts in proportion (12.17k against 12,131 tokens: 0.3 %) | no |
| Status line's `cost.total_cost_usd`, `/usage` "Session", the end of screen reader mode | before: what the terminal saw; now the server's sum for the conversation | no longer |
| `/usage` "of it by agents" | agents and workflow agents that this terminal has seen since it was opened | a part, and called that |
| `/usage` "Usage" | before: tokens of turns without the cache; now both sums | no longer |
| `/usage` "Prompt cache" | requests of the turns in this terminal | by intent: it is about this terminal's cache |
| `/usage` lists, `/stats`, `onlybash usage`, `usage --json` | every reply, by day, project, model, conversation | no: one book |
| `/tasks`, agents panel | one agent: its cost, its tokens without the cache; before, its last reply was missing | no longer |
| a workflow's row | its agents' cost and tokens without the cache | no |
| `/goal` | turns and tokens since it was set, without the cache; no dollars | no |
| `--goal-max` with json: `usage` | before: the phases' own replies; now `cost_usd` with subagents, and the cached tokens | no longer |
| `-p` json and stream-json: `total_cost_usd`, `modelUsage` | the turn with subagents, workflows, goal checks | no |
| the same: `usage` | the conversation's own requests, as in Claude Code | on purpose: reference.md |
| `compact_boundary`, "Conversation compacted" | the messages alone, estimated | with `/context`, which has the system prompt and tools; now said |
| `onlybash session get` | before: always 0; now the server's sum | no longer |
| `onlybash status`, browser UI | no cost and no tokens | – |
| `budget.warning`, "budget exceeded" | what the budget counts: the turn or the conversation, with agents | no |
| telemetry (`token.usage`, `cost.usage`) | every reply when it is counted for the book | no; read in the code, not measured |

Prices: OnlyBash has no table that could grow old. They come from `modelPricing` or the provider's own list of models.
Without one: "price unknown", `total_cost_usd: null`, and a dollar budget says that it does not hold. A sum with such a
model in it now says how many tokens it leaves out. In the code are only Anthropic's factors for the cache (1.25 and 2
times the input price, used when no price for writing is set) and $10 for 1,000 searches.

## Again

`BIN=/path/to/onlybash T=/tmp/ob526 bash scripts/print.sh anthropic|openai`, `scripts/budget.sh …`,
`scripts/screen.sh … [COLUMNS]`, `WALK=resume scripts/screen.sh …`. Needs python3 and tmux; no key, no network.

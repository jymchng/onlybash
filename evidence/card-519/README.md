# Many agents at once (card #519)

Linux/amd64, 29 December 2026. The real program in throwaway homes, a stand-in model (`scripts/st.py`) that can limit the rate, hang or be slow;
1,000 tokens cost $0.10. "Before" is dev of the same morning (v0.8.209; v0.8.211 for the captures), "after" the five branches of this card. No real model was asked, no disk filled.

| Walk | Before | Now |
| --- | --- | --- |
| 20 subagents, 10 nested, `-p` | exit 0 after 19 s with agents at work; nested answers lost | waits for all, each answer arrives |
| the same, 6 requests in 10 s allowed | 175 of 228 requests refused, not done after 91 s, the conversation at attempt 9 of 10 | 51 of 125 refused, all 74 answered after 138 s (123 s is the least) |
| a nested agent writes a file, its parent changes nothing | the file was deleted with the parent's worktree | kept, the report names the place |
| message to an agent that has ended | its answer reached nobody; files went to the session's folder | answer comes back; its worktree is made again |
| two messages at one moment | two turns in one conversation (read in the code, not walked) | one turn, the other message is queued for it |
| message to a name that two agents have | went to the older, ended one | refused, with the ids |
| 12 agents started by a short turn, 100 and 60 columns | the panel stayed empty or had some of them, `/tasks` said "Nothing is running" (`limit-*-before.txt`) | all are there |
| an agent waits for the rate limit | its row showed the last command | `Rate limited · waiting for its turn` (`limit-*-after.txt`) |
| `x` on an agent | its nested agent worked on, at a cost, for nobody; the model read "failed: context canceled" | both stop; "was stopped before it was done" (`agents-*`) |
| `/usage` while agents work | the turns alone, $0.03 of about $3 | the conversation with its agents (`agents-*-after.txt`) |
| `--max-budget-usd 1`, 60 workflow agents, 16 at once, $0.10 each | $1.18 in the result | not changed here |
| the same with 20 subagents, 9 at once | $1.11 | not changed here |
| a finished agent written to again, with that budget | the limit was not passed on (read in the code) | $1.04 |
| workflow of 60, three agents hang | all three seen as running, `x` stops one or the run | the same |
| daemon killed under 12 agents | within 30 s each row says failed and why, the model is told at the next turn | the same |
| `/exit`, `/background`, `/compact` under agents | they go on, the answers wait in the conversation | the same |
| stricter mode while an agent works | holds for its next command | the same |
| a team of two on three tasks | the second claim is refused, a waiting task cannot be claimed | the same |
| a plugin monitor with 3 lines a second beside 4 agents | few turns, each with many lines | the same |

The number in a name is the width of the terminal. The panel depends on when the agents begin: in `agents-100-before.txt` more of them are seen than in
`limit-100-before.txt`.

Not tried: a full disk (a folder without write permission stood for it), a real provider's limit, macOS, Windows by hand.

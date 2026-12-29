# Subagents of a conversation in plan mode (card #491)

Taken in tmux with the built program (`--permission-mode plan`), a throwaway home and a stand-in model. `before` is without this change, at
100 columns; `after-100` and `after-60` have it. `calls.txt` has each subagent's command and what came of it, from the events of the sessions.
The stand-in judge refuses what has "tidy" in it and allows the rest: this shows who is asked, not how well a real judge decides.

| capture | the subagent's command | before | after |
|---|---|---|---|
| `1-changes-a-file` | `make tidy`, which writes a file | refused, the judge is not asked | the judge is asked and refuses |
| `2-finds-something-out` | `make test` | refused, the judge is not asked | the judge allows it, it runs |
| `3-writes-itself` | `python3 -c 1; echo three >> notes.txt` | refused, the judge is not asked | the same |

`notes.txt` is unchanged each time.

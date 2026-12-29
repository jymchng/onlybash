# Card #486: the first hour in the terminal, screen by screen

One walk through the built program in tmux, at 100x30 (dark), 60x20 (light), 160x50 (ANSI) and
100x30 with `NO_COLOR`, against a stand-in model that streams at about a person's reading pace.
Compared with Claude Code's public documentation and changelog. `.ansi` has the colours: `cat` it.

| Screen | Verdict |
| --- | --- |
| Trust question | Good. "No, exit" is chosen first, and typed text answers nothing. |
| No provider set up | **Wrong:** three commands and the shell again, where Claude Code asks how to sign in. A PR of its own. |
| Welcome, prompt | Good; the logo gives way at 60 columns and at 20 rows. |
| `/` menu | Good; cut with `…` at 60 columns. |
| `?` keys | **Mended:** at 60x20 the list pushed the prompt and its own first rows out of the window (10, 11). |
| Prompt with `NO_COLOR` | **Mended:** no cursor could be seen (12, 13). |
| First sign of life, streamed answer, table, code | Good. |
| Answer after a call | **Mended:** no blank line above it until it was whole, then everything below jumped down (05 to 07). |
| Permission question | Good. A long rule under "in this project" breaks inside a path, on purpose: it is shown to the letter. |
| "No" to it | **Mended:** the question "What should OnlyBash do instead?" came twice, the second time as if the model had said it, and the call counted as "ran … · failed" (01 to 04). A message typed meanwhile was lost; `TestInboxWaitsWhenDeclined`. |
| `/background PROMPT`, then a "no" | **Mended:** the prompt was gone (16); it is the next turn (17). The same holds for another agent's message. |
| Several questions at once | Good. The main turn and two agents asked together (18, 19) and got no, yes, no: each answer reached the question on the screen. An Enter 80 or 250 ms after a "no" approved nothing in the question that followed. |
| A change to a file | **Wrong:** `(No output)` under the call; only a window of 160 columns, where the changes open at the side, showed what changed. The next PR of this card. |
| Long command | Good: its last lines run along, ctrl+b is named. **Mended:** `… +1 line` took the row that the line itself needs. |
| Provider overloaded, wrong key | Good: a countdown with the attempt, and the command that mends it. |
| Plan and its question | Good; at 60x20 the plan scrolls and says so. |
| Todos | Good. |
| Subagent | **Mended:** "ctrl+o to view" named the key of the transcript; it is ctrl+x a (06). |
| Compaction | **Mended:** when a turn ran meanwhile, for a finished agent, the working line kept the words of that turn (14: `Brewing…`); it says `Compacting conversation…` (15). |
| Stopped turn | **Mended:** "what should the Agent do?" beside "What should OnlyBash do instead?": now one sentence. |
| `--resume` list | **Mended:** the list stayed on the screen behind the conversation and after it (08, 09). |
| Exit | Good: the command to go on. |

The program hides the terminal's own cursor and draws one. Input methods that open their window at
the terminal's cursor open it at the lower left. This is not changed here.


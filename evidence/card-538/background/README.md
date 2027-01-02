# `Ctrl+B` on a `!` command (card #538)

2 January 2027, on Linux, with the stand-in model of `../probe`:
`SHOTS=FOLDER COLS=100 ../probe/tm.sh onlybash TMP walk.steps`. `new-100` and `new-60` are this change at 100 and 60 columns; what it was before is in `../together/new-100`: `Running…` and nothing else, `Ctrl+B` did nothing, and `Esc` lost the line.

| Screen | Typed | Shows |
| --- | --- | --- |
| 01, 02 | `!` and a loop that prints 14 lines in 14 seconds, as the first thing in the conversation | the newest five lines, how many came before, the time, and after two seconds the hint |
| 03 | `Ctrl+B` | the shell's id in place of the output, `1 shell` in the footer, no turn |
| 04 | `↓`, `Enter` | its page, with the output from the first line on |
| 05 | nothing | it ends, and the agent hears of it |
| 06 | the loop again, `Esc` | the line is gone from the conversation and back in the prompt |
| 07 | `!echo a; echo b; sleep 977`, `Ctrl+C` | back in the prompt, and interrupted in the conversation |
| 08 | `!sleep 977`, a draft, `Esc` | the draft stays |
| 09 | `!sleep 977`, a message, `Ctrl+B` | the message goes at once |
| 10 | `!sleep 976`, and the terminal is closed; `onlybash -c` | the command in the background runs on (1 shell), `sleep 976` was ended |
| 11 | `↓`, `Enter`, `x` | stopped; no process and no folder is left |

`claude-code-100` and `claude-code-60` are Claude Code 2.1.355 with the same keys.

Different on purpose: Claude Code names the file of the output, OnlyBash the tool that reads it. A command in the background goes on when the terminal closes, like the agent's own; Claude Code asks at `/exit`.

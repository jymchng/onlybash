# A used skill stays after a summary (card #541)

`before` is the released v0.8.220, `after` this branch, in tmux with a stand-in model (its token counts mean
nothing). A skill `board` of 15 KB is typed as `/board x`.

| File | What was typed |
| --- | --- |
| `01-compact-right-after-a-skill` | `/board x`, `/compact`. Before: compacted, and the instructions were gone. After: refused, as there is nothing to gain |
| `02-the-same-at-60-columns` | the same window, narrower |
| `03-compact-later` | four long answers more, `/compact` again. After: the transcript carries the 15,724 bytes of the skill; before, nothing of it |

## With real models

The window in tmux, real requests, with the facts read from the transcript and the files. Two models:
gpt-6-luna over an Anthropic-shaped address, gpt-6.2-sol over an OpenAI-shaped one. Each row: three runs with each model.

| Case | Before | After |
| --- | --- | --- |
| A 15 KB skill (a manual in stages) typed, its first stage done, a file read, `/compact`, then: which command of the next stage comes first? | one run each, without the file: the skill was not carried. luna loaded it again, sol: "the summary doesn't include Stage 1" | carried whole in 6 of 6, answered from it in 6 of 6 |
| `/compact` at once after that skill's first stage | compacted, without the skill | luna 3 of 3 compacted with the skill, for no gain in one (5.2k to 5.3k tokens shown); sol 3 of 3 refused, nothing changed |
| A 20 KB skill with a rule for the last line of every answer and for the format of a file, `/compact`, three more prompts | one run each: luna 3 of 3 answers by the rule, sol 0 of 3 | 18 of 18 answers by the rule, the file exact in 6 of 6 |

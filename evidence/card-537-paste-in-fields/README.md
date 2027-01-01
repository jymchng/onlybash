# A paste into another field than the prompt (card #537)

`before` is the released v0.8.216 (the later releases show the same for a paste of
one read), `after` this branch, both in tmux at 100 and 60 columns with a stand-in
model and an empty home folder. 1 to 3: twelve lines `rowN`, tab, `and more`, with the
carriage returns that a terminal sends. `.txt` is the screen as text, `.ansi` the
same with its colours (`cat` it).

| File | Pasted into | Before | After |
| --- | --- | --- | --- |
| `1-own-answer` | the free-text row of a question | the lines run into each other, the last one is not seen | the last six rows, with their lines |
| `2-model-filter` | the filter of `/model` | lines run into each other | one line with spaces |
| `3-agents-task` | the task of the agents view | lines run into each other | the lines |
| `4-agents-find` | ctrl+f in the agents view, `readme` | searches `[readme]` and finds nothing | searches `readme` |
| `5-screen-reader-at-a-question` | a question in screen reader mode, `1 and more` | the text is gone, and nothing is said | it is the draft, and the question says that it waits |

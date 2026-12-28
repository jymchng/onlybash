# Card #483, number 1: after a compaction

`walk.sh BIN part1.sh COLUMNS SHOTS` in a throwaway home with `autoCompactTokens` 100000 and bypass mode: the branch in `100` and `60` (columns);
`before-100` is a build of dev that has another part of this card (number 2) but not this one. `api.py` is the model. No request went to a real model.

| | Before | After |
| --- | --- | --- |
| 01, 02 three commands change seven files, then `/compact`; the transcript view | | the same |
| 03 what the model reads with the next prompt | the summary | the summary, and the names of the five files changed last |
| 04 a model that reads a large file after every summary, and says each time that 99,000 tokens are used | goes on and on; stopped by the end of the walk | stops after the third summary in a row, and says what to do |

In 04 the number of tokens is made up by the stand-in, so the sentence counts what it cannot find in the conversation as loaded at the start.

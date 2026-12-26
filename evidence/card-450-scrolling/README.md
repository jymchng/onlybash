# Card 450, part 2: scrolling

The real binary of this branch in tmux at 100 and 60 columns, with a stand-in model.

| File | What was done | Shows |
| --- | --- | --- |
| 01 | `PgUp` after a long answer, while a command runs | half a screen; the prompt above the view in the first row; how much is below in the last |
| 02 | `Ctrl+Home` | the start of the conversation |
| 03 | `PgDn` twice, then the command ended | the last row counts the new messages, and the view stays |
| 04 | a click on the first row | that prompt, under the row |
| 05 | a click on the last row | the end again |

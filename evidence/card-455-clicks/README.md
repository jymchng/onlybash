# Card 455, part 1: clicks

The real binary of this branch in tmux at 100 and 60 columns, with a stand-in model. This tmux does not report the focus.

| File | What was done | Shows |
| --- | --- | --- |
| 01, 02 | a click on a word of the prompt, then a word typed | it goes in where the click was, also in the second row at 60 columns |
| 03, 04 | `/co`, then the wheel over the menu | the menu's cursor moves |
| 05 | a click on `/usage` in that menu | taken into the prompt, as with `Enter` |
| 06, 07 | `/config`, a click on `Show tips` | the next value |
| 08 | a click on `↓ N more` | the end of the list, and nothing chosen |
| 09, 10, 11 | a permission question, a click on `Yes`, and one more | the first click only goes there; the second approves |
| 12, 13 | a click on `… +47 lines`, then on the call | open in place, and closed again |
| 14, 15 | the same for what a `!` command wrote | |

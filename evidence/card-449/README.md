# Card 449: what you type into an open question

The real binary of this branch in tmux at 100 and 60 columns, with a stand-in model.

| File | What was done | Shows |
| --- | --- | --- |
| 01 | manual mode, a command that is asked about | the question |
| 02 | `also add 2 tests`, letter by letter | the sentence is a draft below the question, and its `2` picks nothing |
| 03 | `Enter` more than a second later | the sentence is sent, and the question is still open |
| 04 | `Enter` again | now the command runs |
| 05 | a paste of `1` and a second line | a draft, no answer |
| 07 | after `Ctrl+C`: one space | nothing to show, so the hint asks for one more `Enter` |
| 08 | `Enter` | the question is still open, with its usual hint |
| 10, 11 | `PgUp` twice, then `/rewind` | the answer of the command is in view |

Before this change (`evidence/card-448`, 04 and 08 to 10) the letters were lost, that `Enter` approved the command, and the answer stayed below the view.

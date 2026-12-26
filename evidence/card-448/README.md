# Card 448: common moments, walked by hand

The program of v0.8.195 plus #632 to #634 in tmux at 100 and 60 columns, with a stand-in model that repeats what it read. Only moments that
differ from what Claude Code's public documentation says are kept here. Claude Code itself was not run.

| File | What was done | Shows |
| --- | --- | --- |
| 01 | first start in a repository | the question about trust is a line in the shell |
| 02 | two messages while the model writes, then `Up` | only the last one comes back |
| 03, 04 | `PgUp`, then `/rewind` | the answer of the command is below the view; only the count of lines changes |
| 05 | `PgDn` | `/rewind` is a printed list, not a menu |
| 06 | `Ctrl+R`, then `slo` | one match on one line |
| 07 | `/clear`, `/resume` | one project; no preview, no renaming |
| 08 to 10 | a permission question is open; `also add a test` and `Enter` | the letters are not shown and are lost. The `Enter` came more than 0.7 s after the last letter, and approves the command; right after a letter it does nothing (not in a capture) |
| 11 | one `Ctrl+D` on an empty prompt | the program has ended; nothing says how to come back |

Not visible in a capture: dragging and clicking with the mouse, `Ctrl+Home` and `Ctrl+End` change nothing on the screen.

# `/goal` with `-p` (card #538)

`before.txt`: `dev` at d6a1921aa. `after.txt`: this branch. The same commands, with a stand-in model that says twice that the goal
is not met and then that it is (with NEVERWORD in the goal: that it cannot be met). What is printed is stdout and stderr together.
The lines of `stream-json` are shortened to their type and text.

`terminal-100.txt`, `terminal-60.txt` (and `.ansi`): the same command typed in tmux at 100 and 60 columns, where each check is shown.

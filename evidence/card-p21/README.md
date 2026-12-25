# Card P21

The real program in tmux with a stand-in model, at 100 and 60 columns. `cat` an `.ansi` file to see its colours. The last row is a status line that names the worktree.

| Screen | Shows |
| --- | --- |
| 01 | The agent called `enter_worktree`; the next prompt's command runs in the worktree |
| 02 | A command that goes to the main checkout is refused |
| 03 | `exit_worktree` with `remove` asks, because a file is not committed |
| 04 | After a no the worktree stays, and the conversation in it |
| 05 | After a yes it is gone, and the conversation is back in the project |

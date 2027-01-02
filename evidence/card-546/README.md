# `msg --wait host:name` prints the answer to its message (card #546)

Two OnlyBash servers on one computer, a stand-in model, tmux at 100 and 60 columns.
`before-100`: v0.8.221 on both sides. `after-*`: this branch on both sides.

1. A terminal on the host's conversation "there", manual mode, typed: `run: touch made`. It asks for permission (`01`).
2. In another terminal: `onlybash msg --wait lab:there 'which branch?'; echo exit code $?`. It waits.
3. Esc on the question in the first terminal: the turn ends without having read the message, and the host starts another for it (`04`).

`03` is the terminal that waits. Before, it printed "Stopped: you declined a permission prompt. …", which answers nothing
that was asked, with exit code 0. Now it prints what the turn said that read the message.
The stand-in model repeats only the end of what it was told.

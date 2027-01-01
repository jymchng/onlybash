# A goal without a terminal (card #544)

The real program in tmux at 100 and 60 columns, with a stand-in model whose goal check says "not met"
twice and then "met". `cat` an `.ansi` file to see the colours.

* `100/`, `60/`: `/goal` during a turn, `/background`, then `attach`: the turns the daemon went on with;
  `/goal` in the attached session, its sheet, and its checks.
* `100-esc/`, `60-esc/`: Esc pauses the goal, the next message takes it up.

# /subtask directly after /branch (card #487, P134)

Captures of the built program in tmux at 100 and 60 columns, in a throwaway home, against the stand-in model `../api.py`. `before-*` is version 0.8.190, `after-*` a local build that has all four pull requests of card #487. Made with `../walk.sh BIN branch.sh COLUMNS SHOTS`.

1. `/branch try`, then `/subtask` before any prompt in the copy. Before: "Could not start it. there is no conversation yet". After: the subagent works and its answer comes to the copy.
2. `/tasks` in the copy.

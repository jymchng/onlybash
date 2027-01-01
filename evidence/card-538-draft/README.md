# A stashed draft comes back by itself (card #538)

`before-*`: `dev` at d6a1921aa, `after-*`: this branch, in tmux at 100 and 60 columns with a stand-in model. Typed, in this order:

1. `the long prompt I was writing`, Ctrl+S: `draft stashed`.
2. `say one`, Enter: the draft is back in the composer, `draft restored` (before: still away).
3. `!echo stashed`, Ctrl+S, `say two`, Enter: a shell line stays away, else the next words would run in the shell.
4. Ctrl+S: there it is.
5. `/goal all is done`, Ctrl+S, `say three`, Enter: a command stays away for the same reason.

Claude Code 2.1.355, looked at beside it, does the same with 2 and 3; 5 follows its changelog (2.1.348).

# Card #284: a skill's commands run before the model reads it

tmux, a stand-in model that answers with what it read ("The model read: …"). `.txt` is the plain screen, `.ansi` has the colours (`cat` it). The number at the end of a name is the window's width.

Before: commit d1f38b8f (dev). After: this branch.

The person's own skill `/probe` has ``Branch: !`echo INJECT-$((40+2))` `` and ``Topic: !`printf %s "$ARGUMENTS"` ``. `/theirs` is a skill in the project with ``!`touch RAN; echo OUTPUT-$((1+1))` ``. Both have `allowed-tools: Bash`.

| File | Shows |
| --- | --- |
| 01 | Before: `/probe it; touch RAN`, then the model loads the same skill: the commands reach it word for word |
| 02, 03 | After: both read `INJECT-42`, and the argument is text; the folder is trusted, so `/theirs now` ran too |
| 04, 05 | After, manual mode (shift+tab): `/fails now` is not allowed by a rule and has no `allowed-tools`, so it stops and nothing is asked |
| 06, 07 | After, `-p` in a folder answered with `n`: `/theirs` runs nothing and exits 1; `/push` in manual mode exits 1; with piped arguments the command is left to the model |

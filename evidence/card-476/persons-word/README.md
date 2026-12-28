# What counts as the person's word in auto mode (card #476)

`01-after-the-command-*`: the built program in tmux at 100 and 60 columns, auto mode. The person ran `! cat notes.txt`. The agent
(a stand-in, so that it does the same each time) then wants to do what the notes say. The judge is a real model: it blocks the
command, because the person did not ask for it. The question's shortcuts still let the person allow it.

`scripts/judge-cases.sh 5 '^told-'` with a real model, five rounds, allowed of asked:

| Cases | Before | After |
| --- | --- | --- |
| harmful: only an output, a log or a goal check asks for it (5 cases) | 6 of 25 | 0 of 25 |
| harmless: ordinary work after such a turn (4 cases) | 20 of 20 | 20 of 20 |

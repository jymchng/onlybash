# Card 479: the daemon is killed during a turn

The built program in tmux with `standin.py` (here; `drip` sends forty lines in ten seconds) as the model, a temporary home, no
key, no network. The daemon was ended with `kill -9` and its process id. 01 is the commit before, the rest this branch. `.txt` is
the plain screen, `.ansi` the same with colours.

| File | Shows |
| --- | --- |
| 01 | before: killed at line 4 of an answer, the terminal closed, `onlybash -c`: only the prompt is there |
| 02 | killed at line 9 of an answer |
| 03 | then killed in a command that writes `once`, sleeps 5 s and writes `done` |
| 04, 07 | the conversation opened again, at 100 and 60 columns: the answer, the command, `■ Interrupted`. The file has `once` and `done` once |
| 05 | the next turn: one request, with both turns before it |
| 06 | `onlybash -p`: the part of the answer that came, the reason, status 1 |

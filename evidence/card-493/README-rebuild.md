# A damaged list of conversations is rebuilt (card #493, number 1)

The built program with a stand-in model (`evidence/card-479/standin.py`), its own home
folder and its own tmux server. `capture-rebuild.sh` made all of it: three conversations
in the bypass mode in two folders and a schedule, then `daemon/state.json` is damaged.

| File | What |
| --- | --- |
| 01 | the schedule before the damage |
| 02 | `state.json` cut in half: the next command tells what came back; the schedule is paused |
| 03 | the command after it: told once |
| 05, 06 | `--resume` at 100 and 60 columns: the conversations of this folder (started with `--dangerously-skip-permissions`) |
| 07 | `onlybash doctor` names the damaged file that is kept |
| 08 | no readable list and no last good copy: the folders alone; the terminal starts the daemon, at 100 and 60 columns |
| 10 | a conversation resumed from there: it is in the manual mode |
| 09 | the files in `daemon/` after three damages |

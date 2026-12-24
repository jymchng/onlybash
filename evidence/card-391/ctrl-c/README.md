# Card #391: Ctrl+C on `onlybash -p`

The real program in tmux, 100 and 60 columns, with a stand-in model that runs
the command after `run:`. Typed: `onlybash -p "run: sleep 6; echo still >
after-ctrl-c.txt"`, Ctrl+C after 3 seconds, `echo exit code $?`, and 6 seconds
later `ls` and `onlybash agents --json`.

| File | Shows |
|---|---|
| `before-100-columns`, `before-60-columns` | v0.8.167: exit code 1, and the command goes on: `after-ctrl-c.txt` is there |
| `after-100-columns`, `after-60-columns` | This change: the turn is stopped, exit code 130, no file |

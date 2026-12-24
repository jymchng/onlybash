# The picker of `--resume` ends when it is told to (card #335)

The real binary in tmux with a stand-in model, on 2026-12-24. "Before" is dev at faa3778e, "after" is this branch. Home folder and project are temporary.

Typed: `y` to the trust question, `hello there`, `/exit`. Then `onlybash --resume` in a new window for each signal, `kill -TERM`, `-INT` or `-HUP` to it, and `kill -QUIT` to one that still ran after 5 seconds. The program's messages went to a file; they are in `runs.txt`.

| File | Shows |
| --- | --- |
| `01-before-5-s-after-sigterm` | before: the picker 5 seconds after SIGTERM, still there; a second SIGTERM and SIGINT changed nothing |
| `before-stacks.txt` | the two goroutines of that process: Bubble Tea waits for its signal handler, which waits to send to a loop that is over |
| `02-after-sigterm`, `03-after-sighup` | after: it ends, and the terminal is as it was (`icanon`) |
| `04-60-columns-the-picker`, `05-60-columns-after-sigterm` | after, at 60 columns |
| `runs.txt` | every run: 3 of 12 hung before, 0 of 24 after. SIGHUP left the terminal in raw mode before (`-icanon`, exit 129), and not after. The times include 300 ms of the script's own waiting |

`.txt` is the plain screen, `.ansi` has the colours (`cat` it).

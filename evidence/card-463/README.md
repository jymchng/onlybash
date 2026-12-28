# Usage metrics over OpenTelemetry (card #463)

The real program in tmux at 100 and 60 columns, with a stand-in model and a
small collector, both on 127.0.0.1. The variables, one of them a header with a
key, were set in the shell.

| File | Shows |
| --- | --- |
| `01-doctor-before-*` | `onlybash doctor` before the background service runs |
| `02-turn-*` | a turn that makes a commit, then doctor: the running service exports |
| `03-other-shell-*` | doctor in a shell without the variable that turns it on |
| `04-config-env-*` | `onlybash config env`: address and headers are hidden |
| `90-what-the-collector-got.txt` | the numbers, sent by `onlybash stop` long before the interval of 60 s; ids are shortened |

The key was looked for in all captures and in `~/.onlybash`: not there.

# Card 422: small commands

The built program in tmux, with a home folder of its own and a stand-in model
that repeats the message and waits six seconds on a prompt with `wait:`. Each
screen at 100 and at 60 columns, as text (`.txt`) and with its colours (`.ansi`,
`cat` shows it). The path of the test folder is shortened.

| Screens | What they show |
| --- | --- |
| `01-*` | `/config key=value`: two settings saved, an unknown one named, a secret refused |
| `02-*` | `/list-agents`, and `/bashes`, which is `/tasks` |
| `03-*` | `/stats` |
| `04-*` | `/debug` with a text: logging is on, the model answers |
| `05-*` | `/background` with a prompt: the session goes on without the window |
| `06-*` | `onlybash respawn` on a working session, on a stopped one, and `--all` |
| `07-*` | `/stop` in the attached session |

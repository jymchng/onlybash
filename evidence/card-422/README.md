# Card 422: small commands, `/cd` and `/sandbox`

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
| `11-*` | `/cd` to a folder that a `Cd(…)` rule refuses |
| `12-*` | `/cd` to a repository that is not trusted: the question |
| `13-*` | after a no: the conversation stays where it is |
| `14-*` | `/cd` during a turn waits, and so does what is typed after it |
| `15-*` | arrived: the message was sent there |
| `16-*` | a command runs in the new folder |
| `17-*` | `/sandbox`: the three modes and the one in use |
| `18-*` | the sandbox is on, with regular permissions |
| `19-*` | a command that writes outside the folder |
| `20-*` | back in the first folder, `/sandbox off`: the other folder's sandbox stays on |

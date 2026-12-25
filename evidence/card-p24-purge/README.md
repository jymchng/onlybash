# Card P24: `onlybash purge PATH`

The real program in tmux at 100 and 60 columns, as plain text (`.txt`) and
with colours (`.ansi`), with a stand-in model and a made-up home. Two projects,
`my-app` with a folder `web`, and `my-app-2` next to it.

| Screen | What it shows |
|---|---|
| `01-*` | refused: a terminal has a conversation of the project open |
| `02-*` | `--dry-run` |
| `03-*` | standard output goes to a file, the question still shows; `n` deletes nothing |
| `04-*` | `y` deletes. The project's files had the same checksums after it |
| `05-*` | nothing is left about `my-app` |
| `06-*` | the session folder of `my-app-2` was replaced with a link: not followed, status 1 |
| `07-*` | the home folder counts without the projects below it; a folder above it is refused |
| `08-*` | a command of the agent, in bypass mode, deletes nothing |

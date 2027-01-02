# Opening another session (card #544)

The real program in tmux at 100 and 60 columns, with a stand-in model. A session in the background, `other work`,
runs in plan mode; the terminal's conversation is in the middle of a turn (`slow 40 please`).
Keys: `←`, the row `other work`, Enter, `/context`, `/export notes.md`, `←`, Esc. `cat` an `.ansi` file to see the colours.

| File | Before | After |
| --- | --- | --- |
| 02 | the session over the first conversation: `› Session …`, `Message @other work…` | an ordinary conversation, with its own name and mode |
| 03, 04 | `/context` and `/export` do not run | they act on `other work` |
| 05 | | Esc in the hub: the first conversation, and its turn goes on |

* `after-100/switch-does-not-start.*`: the settings of the other folder cannot be read. The terminal is back where it was and says why.
* `claude-code/another-folder.txt`: Claude Code 2.1.355 opens a session of another folder, runs a command there, `/tasks`, and goes back.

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

Together with the queue of #1082 (`after-100`, `after-60`):

* `queue-*-1-command-runs.*`: a `!` command runs, and a message and a `!` line wait behind it: the other session is not opened, and nothing of the queue is lost.
* `queue-*-2-queue.*`, `-3-the-other-one.*`, `-4-back.*`: a turn with a queue, the other conversation meanwhile, and the queue after coming back (`TestAQueueStaysWithItsConversation`).
* `rename-*`: MAIN-ONE, `←`, OTHER-TWO, `/rename NEW-NAME`. The daemon then has MAIN-ONE and NEW-NAME.

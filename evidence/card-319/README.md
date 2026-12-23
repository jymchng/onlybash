# Card #319: answers and messages between sessions on two machines

Real binary in tmux, two daemons with their own temporary homes (`laptop` and
`box-1`, which is the remote host `box`), a stand-in model on localhost.
Before: dev at `7f3bab0b`. After: this branch. `-100` and `-60` are the
columns. `.txt` is plain, `.ansi` has the colours (`cat` it). On the laptop
`notifySpawner` is `turn`, so a notice shows at once. The stand-in does what the
text says: `call:` a tool, `say:` an answer, `write back:` a `send_message`
to the one who asked.

`boss` starts `scout` on `box`; then `helper`, another session on the laptop, asks it.

| Files | Typed | Shown |
|---|---|---|
| 01, 02 before | helper: `send_message` to `box:scout`, "The box has 4 cores." | Helper hears nothing; the answer goes to boss. |
| 03 before | helper: scout shall write back "Half of it is done." | Nothing arrives at helper. |
| 04, 05 after | as 01 | Helper gets the answer; boss has only the turn it started. |
| 06, 07 after | as 03; the same in a 60 column terminal | The message arrives, named as from an agent on another machine, then the turn's end. |
| 08 before, 09 after | `onlybash msg --wait box:scout …`, then `--status` | Before "no session matching". After the answer; `--status` says what works. |

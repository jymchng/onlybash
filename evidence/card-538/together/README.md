# Messages typed while a `!` command runs (card #538)

2 January 2027, on Linux, with the stand-in model of `../probe`:
`SHOTS=FOLDER COLS=100 ../probe/tm.sh onlybash TMP walk.steps` (the walk of the new screens). `old-100` is `dev` at 9c0a9c811, `new-100` and `new-60` are this change, at 100 and 60 columns.

Typed: `!sleep 5; echo shell-done`, and while it runs `first message`, `second message`. Then, now: `!echo so far; sleep 987; echo never`, two messages, `Ctrl+X` `Ctrl+S`; and `/compact` with two messages typed while it runs. Before: `!sleep 9; echo late`, `third message`, `Ctrl+X` `Ctrl+S`.

| Screen | Before | Now |
| --- | --- | --- |
| 01 | each message started a turn at once: two answers while the command still runs | both are queued |
| 02 | the output came last | the output is read first, then both messages in the same turn |
| 03 | the third message started a turn by itself, the command went on | `Ctrl+X` `Ctrl+S` stops the command, and the messages go as one turn |
| 04, 05 | not taken | messages typed during `/compact` are queued, and go as one turn after it |

With screen 03 the model was sent, before the messages: the command, `so far` as its output, and "The user stopped this command before it ended. This is its output so far." Nothing of `sleep 987` was left running.

## Claude Code 2.1.355, the same keys

- The messages, a second `!` line and `/clear` are queued, with `⎿  Queued · ctrl+x ctrl+s to send now` under the last, and the prompt says `Press up to edit queued messages`.
- When the command has ended its output starts a turn; then both messages go as one turn; then the second `!` line runs.
- `Ctrl+X` `Ctrl+S` stops the command and sends the messages, also when only a `!` line waits. The output drawn so far goes; `Interrupted` stands in its place.
- Under a running command stands `Running… (2s)` and, after two seconds, `(ctrl+b twice to run in background)`. OnlyBash has neither.
- After `Esc` the stopped command is back in the prompt, in shell mode. In OnlyBash it is not.
- Its requests failed (the gateway refused them), so what its model is sent of the stopped command was not seen. OnlyBash sends the output so far, marked as stopped: our own choice.

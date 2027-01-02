# Messages typed while a `!` command runs (card #538)

2 January 2027, on Linux, with the stand-in model of `../probe`:
`SHOTS=FOLDER COLS=100 ../probe/tm.sh onlybash TMP walk.steps`. `old-100` is `dev` at 9c0a9c811, `new-100` and `new-60` are this change, at 100 and 60 columns.

Typed: `!sleep 5; echo shell-done`, and while it runs `first message`, `second message`. Then `!sleep 9; echo late`, `third message`, `Ctrl+X` `Ctrl+S`.

| Screen | Before | Now |
| --- | --- | --- |
| 01 | each message started a turn at once: two answers while the command still runs | both are queued |
| 02 | the output came last | the output is read first, then both messages in the same turn |
| 03, 04 | the third message started a turn by itself | `Ctrl+X` `Ctrl+S` sends it beside the command, whose output follows |

In `new-60` the two messages were read one after the other, because the stand-in answers within milliseconds: they are sent one by one.

## Claude Code 2.1.355, the same keys

- The messages, a second `!` line and `/clear` are queued, with `⎿  Queued · ctrl+x ctrl+s to send now` under the last, and the prompt says `Press up to edit queued messages`.
- When the command has ended its output starts a turn; then both messages go as one turn; then the second `!` line runs.
- `Ctrl+X` `Ctrl+S` **stops** the command (`Interrupted`) and sends the message. OnlyBash lets the command go on.
- Under a running command stands `Running… (2s)` and, after two seconds, `(ctrl+b twice to run in background)`. OnlyBash has neither.
- After `Esc` the stopped command is back in the prompt, in shell mode. In OnlyBash it is not.
- Its requests failed in this run (the gateway refused them), so what the model was sent was not seen, only the order on the screen.

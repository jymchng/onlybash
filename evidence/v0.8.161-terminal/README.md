# The terminal of v0.8.161, screen by screen

Taken on 2026-12-23 from the released Linux build (`onlybash 0.8.161`, commit 981e140, checksum verified) in tmux, at 100x30 and at 60x24. A local stand-in answers in place of a model; home folder and project are temporary.

- `NN-name.txt`: the screen as plain text. `NN-name.ansi`: the same with colours, to be shown with `cat`.
- `*.steps`: what was typed, in order.

| Folder | Shows |
| --- | --- |
| `1-trust` | the question whether a repository is trusted; No; asked again; Yes and the start screen |
| `2-conversation` | an answer; the four modes after shift+tab; manual mode asks before a command; Yes and Esc; a long answer and one page up |
| `3-panels` | the command menu, `/help`, `/permissions`, `/usage`, `/context`, `/status`, `/config`, `/schedule`, `/model`, `/resume` |
| `4-two-terminals-and-print` | one conversation in two terminals, and `onlybash -p` |

Not here: the question before a dangerous removal such as `rm -rf ~`. Such a command was not typed on this machine; Go tests cover it.

## Faults these screens show

- `2-conversation/07`: a long text without spaces is cut at the edge and the rest is missing (card #295).
- `60x24/1-trust/01`: the trust question breaks inside words (card #295).
- `60x24/3-panels/05`: `/context` wraps into its own picture; `/usage` and `/config` cut values (card #295).
- `60x24/2-conversation/06`: the second answer is cut (PR #302).
- `3-panels/11`: a name that this version does not know, `/changelog`, goes to the model as a prompt (card #277).
- `4-two-terminals-and-print/03`: the first terminal does not show what was sent from the second; the program says so.
- An earlier run, not kept, showed a command that took -15 ms (card #295).

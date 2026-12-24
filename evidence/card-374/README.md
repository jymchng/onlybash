# Output styles (card #374)

The real program in tmux with a stand-in model, 100×36 and 60×36, in a new git
repository that was trusted at the start. The stand-in answers which style its
instructions name and where it read them. The home folder has the style `Pirate`
(without `keep-coding-instructions`), the project the style `Team`.
Commit: the one that adds this folder.

Typed: `/output-style`; `hello`; `/output-style pirate`; `hello again`;
`/output-style nope`; `/status`; `/config`, `o`, `learning`; `and now`.

| File | Shows |
| --- | --- |
| before | v0.8.167: `Unknown command: /output-style` |
| 01 | the list, with the style in use marked |
| 02 | after the switch the model is told with the next message (message 3); the system prompt still has "Doing tasks", so the cached start of the conversation is the same |
| 03 | a name that does not exist |
| 04, 05, 06 | `/status`, `/config`, and what `o` does there: the list, with the command started |
| 07 | the style chosen there counts from the next message (message 5) |
| print-mode.txt | `-p` in a repository that is not trusted: the default, a style from `--settings`, `/output-style`, a conversation continued with another style, the project's own style refused with the reason, `--bare` |

`100/` and `60/` are the two widths; `.ansi` has the colours.

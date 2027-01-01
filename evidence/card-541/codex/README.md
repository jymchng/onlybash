# Skills over a ChatGPT (Codex) login (card #541)

gpt-6-luna through the ChatGPT provider, 1 January 2027, throwaway homes: 119 requests in all, with the runs that
found the fault. "Followed" is read from files and the transcript, never from what the model says of itself. The
runs counted here were in manual mode with allow rules for the shell and edits, the board's skill in plan mode or with
each command approved by hand, and with stand-ins for `gh`, `docker` and the like.

| Case | Found | Loaded | Followed to the last step |
| --- | --- | --- | --- |
| `release-pack`, chosen by its description: a script, a reference file in a subfolder, 592 lines, the last step at the end | yes | by the model | `-p` 1 of 1, window 1 of 1 |
| the same after `/compact` | | carried, cut at 20,000 bytes | 1 of 1 |
| the same after `--resume` (`-p`) and `--continue` (window) | | in the conversation | 2 of 2 |
| `/crate-tag basalt Callao`, with `$0`, `$1` and `$ARGUMENTS` | yes | typed | `-p` 1 of 1, window 1 of 1 |
| `/pelican-long`, a 20 KB rule for every answer: after `/compact`, and after `--continue` | yes | typed | 4 of 4 answers, the notes file exact |
| `/pelican-long /crate-tag basalt Callao`, `/compact`, "the same tag for jasper and Paita" | yes | both typed | both followed, both carried (the second was not before) |
| `/kanban-relentless BOARD.md`, a dry run, its folder a link | yes | typed | began with the first stage and stopped there as the board says, nothing changed: window 3 of 3, `-p` 1 of 1. All four in plan mode, which refused some checks of that stage in two of them |
| the same in plan mode, `/compact`, "which command of the next stage comes first?" | | before: gone, the model loaded it again. After: carried whole | 1 of 1 from what was carried; after `--continue` too |
| `/goal /kanban-relentless BOARD.md`, a dry run | yes | by the model | manual mode: first stage, goal achieved. Plan mode refused a check of that stage, and the goal said so |

`-p "/goal …"` does not run: `/goal` is a command of the terminal here.

| File | What it shows |
| --- | --- |
| `01-kanban-relentless-in-plan-mode` | the skill, a file read, `/compact`, a question that only the skill answers; 100 columns |
| `02-the-same-at-60-columns` | the same window, narrower |

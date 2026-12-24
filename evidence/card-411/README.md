# Card #411: what a day of use had left

The real program in tmux with a stand-in model. `before` is 4c2240fb (dev with
the faults of card #391 mended), `after` is this change. Each state is there at
100 and 60 columns, as text and with colours (`.ansi`); the export is a file.
The project's path is replaced by `/tmp/demo`.

| State | Typed | Before | After |
|---|---|---|---|
| `1-stopped-turns-reopened` | Esc in an answer, Esc in a running command, `/quit`, `onlybash --continue` | No mark, and the command's output is gone: `command interrupted: context canceled` | `■ Interrupted` where each was stopped, and the output |
| `2-export` | `/export out.txt` in the same conversation | The same | `■ Interrupted`, and the output |
| `3-tab-at-once` | A command that asks; Tab and `use a better name` in the moment the prompt appears | Both are lost; the ctrl+b hint shows although nothing runs | The comment is there, no hint |
| `4-stopped-in-the-hub` | `←`, a prompt for a new session, open it, Esc | `■ cancelled` | `■ Interrupted`, as in the conversation |
| `5-joined-emoji` | An answer with a family of four joined emoji at the edge | The last one runs into the next row and shifts the screen | It is cut at the edge |
| `6-print` | `-p` as JSON with no provider; an unknown option; `kill -TERM` while the daemon is stuck (`kill -STOP`) | Nothing on stdout; Go's list of all options; 65 seconds | A result line; one line; 7 and 8 seconds |

# Card #391: a day of use

The real program in tmux with a stand-in model that streams 30 slow lines
after `slow: 30` and runs the command after `run:`. `before` is dev with the
Ctrl+C fix of PR 407, `after` is this change. Every state is there at 100 and
60 columns (`NAME-100-columns`, `NAME-60-columns`), as text and with colours
(`.ansi`). The project's path is replaced by `/tmp/demo`.

| State | Typed | Before | After |
|---|---|---|---|
| `1-after-esc` | Esc in an answer, then Esc in a running command | The answer so far and the command's output vanish | Both stay |
| `2-esc-esc-at-once` | Another answer, two Escs in one key press | The turn goes on; the stopped command's output shows under it | The turn stops, no stale output |
| `3-stopped-turns-reopened` | `/quit`, `onlybash --continue` | The stopped answers are missing, for the model too | They are there |
| `4-shell-line-reopened` | `! ls`, `/compact`, `! git log --oneline`, `/quit`, `onlybash --continue` | The text the model gets, as if typed: the summary and `<bash-input>` | A summary notice, and the `!` line as it was |
| `5-rewind` | `/rewind` | The same raw text in the list | `!git log --oneline` |
| `6-rewound` | `/rewind 2` | The raw text in the input | `!git log --oneline` in the input |
| `7-resume-picker` | `/clear`, `/resume` | "The user ran a command in their shell…" | `!git log --oneline` |
| `8-print-resume` | `onlybash -p --resume nope hi` | The picker opens and waits | An error, exit code 1 |
| `9-print-output` | `-p` with a full output, with `--max-turns 1`, and into `head -c 20` | Exit code 0; usage 0; the closed pipe leaves the turn running, which writes `late.txt` | Exit code 1; the real usage; the turn is stopped |

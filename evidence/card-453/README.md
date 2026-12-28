# `/rewind` as a menu (card #453, part 1)

The built program in tmux, at 100 columns and, for the list, at 60, against a stand-in model. `before-100` is v0.8.190: `Esc Esc` prints a numbered list into the conversation.

| File | What it shows |
| --- | --- |
| `01` | `Esc Esc`: the list, the newest prompt marked, with the files that each turn changed |
| `02` | `Enter` on the first: the menu for that prompt |
| `04` | `Esc` twice: nothing of it stays in the conversation |
| `05`, `06` | after `/clear`: the conversation before is the first row, and `Enter` resumes it |

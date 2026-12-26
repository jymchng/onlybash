# Leaving a conversation (card #451, part 1)

The built program in tmux, at 100 and 60 columns, against a stand-in model. `before-one-ctrl-d` is v0.8.190: one `Ctrl+D` ends it without a word (the path of the program is shortened).

| File | What it shows |
| --- | --- |
| `01` | the first `Ctrl+D` |
| `03`, `04` | `/exit` during a turn, with a command in the background: nothing stops, so no question; the turn wrote its file after the terminal had left |
| `05` | `/exit` while a workflow runs |
| `07`, `08` | "Leave", and the conversation opened again: the workflow was stopped, as the question said |
| `09` | "Move to the background and leave" |

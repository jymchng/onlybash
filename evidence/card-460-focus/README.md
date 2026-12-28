# The focus view, and other settings of the screen (card #460)

Taken in tmux from a build of this branch (on top of dev 71175307), at 100x40, `03` at 60x30, `07` and `08` at 100x24. A local stand-in answers in place of a model and calls three shell commands; home folder and project are temporary. `NN-name.txt` is the screen as text, `NN-name.ansi` the same with colours, to be shown with `cat`.

| Screen | Typed before it | Shows |
| --- | --- | --- |
| `01` | `hello there`, `change the list` | the conversation as always |
| `02` | `/focus` | the last prompt, one line for the tools with the changed lines, the answer |
| `03` | window at 60 columns | the same there |
| `04` | `Ctrl+O` | everything, as always |
| `05` | `change the list` | the view while the turn works |
| `06` | `/quit`, `onlybash --continue` | the next start is in the focus view, too |
| `07` | with `"maxProseWidth": 50, "autoScrollEnabled": false, "verbose": true`: `change the list` | the view stays while the turn works, and the last row counts what is below |
| `08` | `Ctrl+End` | the text wraps at 50 columns, the table and the code do not; the three calls are unfolded |

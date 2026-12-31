# Card #537: a line question waits for its own answer

The built program (this branch) in tmux at 100 and 60 columns, with a stand-in model and a temporary home folder.
"fix the bug" and Enter were typed while the program started, in a git repository that was not trusted yet.

1. `TERM=dumb`: the question about the folder waits; a line says that the text above does not answer it.
2. The same with `"axScreenReader": true`.
3. Then `n` and Enter: nothing is started, exit code 1.

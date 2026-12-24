# Card 347: what "don't ask again this session" covers

The real program in tmux with a stand-in model, manual mode, at 100 and 60 columns.
`before-*` is dev at 0a578d84, `after-*` this branch.

Typed: `run: sort "$PWD/main.go"`, then choice 2 (don't ask again for `sort` commands),
then `run: sort -o out.txt main.go`; after the change also `run: git -C . push` (not run).

- `01` the second choice; after the change it says what it leaves out.
- `02` before: the file is written without a question. After: it asks, for exactly this command.
- `03` git with an option first: the answer names the subcommand, not all of git.

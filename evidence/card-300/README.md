# Card #300: commands know the home folder, the user and the language

Real binary in tmux, a stand-in model on localhost, a temporary home with a
`.gitconfig` (name `Example Person`). The terminal had a made-up
`OPENAI_API_KEY` and `NPM_TOKEN`. Before: `d1f38b8f`. After: this branch.
`-100` and `-60` are the columns. `.txt` is plain, `.ansi` has the colours.

| Typed | Before | After |
|---|---|---|
| `run: git add main.go && git commit -m first; git log --format='by %an'` | 01, 02: `Author identity unknown` | 08, 09: `by Example Person` |
| `run: echo ~; go env GOCACHE` | 03, 04: `~` and `off` | 10, 11: the home folder and the cache in it |
| `run: echo keys: $OPENAI_API_KEY $NPM_TOKEN; env \| cut -d= -f1 …` | 05, 06: only `PATH` and `PWD` | 12, 13: `HOME LANG PATH PWD TERM USER`, and still no key |
| `run: echo x > ~/.bashrc` in auto mode | 07: blocked | 14, 15: blocked; the home folder had no `.bashrc` afterwards |

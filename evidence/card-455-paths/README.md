# Card 455, part 2: a path in an answer

The real binary of this branch in tmux, with a stand-in model that repeats the prompt. A file opens from 110 columns, so all steps are at 120, and at 100 and 60 columns those where something else happens.

| File | What was done | Shows |
| --- | --- | --- |
| 01 | an answer names three files | two are underlined (in the `.ansi`); `none.go` is not there. At 100 and 60 columns none is |
| 02 | a click on `internal/shapes/area.go:42` | the file at that line. At 100 and 60 columns nothing |
| 03 | `PgDn` | the file scrolls |
| 04 | typing | goes to the prompt |
| 05 | `Ctrl+X F` | the last path, `odd.txt`, whose escape sequence is written out. At 100 and 60 columns a line that says from which width |
| 06 | `Ctrl+X F` in 05 gave the file the keys, then `Esc` | closed |

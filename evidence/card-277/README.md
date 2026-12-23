# Card #277: a name that is no command

The real binary in tmux with the stand-in model, 100x30 and 60x20; `.txt` is plain, `.ansi` has the colours (`cat` it).
"Before" is commit 096e68f, "after" is this change. Typed in both: `/hepl`, `/undo 1`, `/permisions list`,
`/var/log/syslog is full`. The stand-in counted the requests to the model: 4 before, 1 after (the path).

| File | Shows |
|---|---|
| `01-before-unknown-name-100` | `/hepl` is sent to the model, which answers |
| `02-before-alias-and-typo-100` | `/undo 1` (a documented alias) and `/permisions list` are sent too |
| `03-before-alias-60` | The same for `/undo 1` at 60 columns |
| `04-after-100` | `Unknown command` with the closest name; `/undo` runs `/rewind`; the path is a prompt |
| `05-after-60` | The same at 60 columns: the suggested name stays in one piece |
| `06-after-path-60` | The path is a prompt at 60 columns |

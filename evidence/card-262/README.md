# Card #262: the permission mode over a daemon restart

Real binary in tmux with the stand-in model, `permissions.defaultMode:
"bypassPermissions"`. *Before* is `origin/dev` at the time (01 to 04), *after*
is this branch (05 to 09). `.txt` is the plain screen, `.ansi` the same with
colours (`cat` it).

Typed: `hello`, shift+tab until `accept edits on`; the terminal is closed;
`onlybash restart`; `onlybash --resume ID`; from another shell `onlybash msg ID
'run: echo x > made-by-a-message'`.

| File | Shows |
| --- | --- |
| 01, 05 | the mode is accept edits |
| 02, 06 | resumed after the restart: bypass permissions before, accept edits now |
| 03, 07 | the message's command: it ran before; now it waits for an approval, and the file was not written |
| 04, 08 | the same at 60 columns |
| 09 | a conversation in bypass, resumed with `defaultMode: "acceptEdits"`: it continues in accept edits and says so |

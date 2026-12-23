# Card #280: the effort level is still there at the next start

Screens of the real program in tmux with a stand-in model that answers with the
`reasoning_effort` of the request it got. "before" is `dev` at 8fe812b, "after"
is this branch. `.txt` is the screen as read, `.ansi` has the colours (`cat` it).
The number in the name is the width in columns.

| Files | Typed | Shows |
| --- | --- | --- |
| 01, 03 before | `/effort high`, `hello`; quit and start again; `/effort`, `hello again` | the level is gone, the request carries none |
| 02, 04 after | the same | high, from the user settings; the request carries `high` |
| 05, 06 | then `/status` | the level and where it comes from |
| 07, 08 | a new start: `/effort max`, `/effort low --session`, `/effort auto` | what is for this session only, and the saved level removed |
| 09, 10 | started with `ONLYBASH_EFFORT_LEVEL=low`: `/effort high` | saved, and the variable decides |
| 11 | the same window made 60 columns wide | the prompt box follows; earlier lines are cut, as before this change |
| 12 | `onlybash agents`, a task, Up, Enter | a session started there carries the saved `high` |

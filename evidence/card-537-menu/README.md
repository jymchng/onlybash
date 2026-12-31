# A command or file picked in front of other text (card #537)

`before` is the released v0.8.216, `after` is this branch, both in tmux at 100 and
60 columns with a stand-in model and an empty home folder. `.txt` is the screen as
text, `.ansi` the same with its colours (`cat` it).

| File | What was typed | Before | After |
| --- | --- | --- | --- |
| `1-slash-menu-open` | `explore this machine`, Home, `/con` | `/conexplore this machine`, the menu marks `/config` | the same |
| `2-slash-after-tab` | then Tab | `/config this machine` | `/config explore this machine` |
| `4-slash-after-enter` | Ctrl+_ to take that back, then Enter | `/config this machine` | `/config explore this machine`, not sent |
| `6-file-after-tab` | `explain this file`, Home, `@mai`, Tab | no menu: `@maiexplain this file` | `@main.go explain this file` |
| `7-slash-after-click` | `explore this machine`, Home, `/co`, a click on `/compact` | `/compact this machine` | `/compact explore this machine` |

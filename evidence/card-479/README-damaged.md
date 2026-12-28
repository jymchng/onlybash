# Card 479: a full disk, damaged files, files of another owner

The built program in tmux with `standin.py` (it comes with README-killed.md, pull request 738) as the model. The home folder is a tmpfs of 5 MB in a mount namespace of its own,
filled with `dd`: no real disk was filled. No key, no network. `.txt` is the plain screen, `.ansi` the same with colours.

| File | Shows |
| --- | --- |
| 20 | before: a full disk; git's lock file in the line about `/rewind` |
| 21 | before: `onlybash stop` says `✓ daemon stopped`; opened again, two of three turns are gone |
| 22 | before: a conversation's file cut in half or empty, each other file as well |
| 30, 40 | a full disk, at 100 and 60 columns |
| 31 | `status`, `stop` and `restart` meanwhile |
| 32 | `/restart-daemon` meanwhile |
| 33, 34 | there is room again: `stop`, and the conversation opened again, whole |
| 35, 45 | the conversation's file cut after 700 bytes, opened, at 100 and 60 columns |
| 36 | the next turn goes on |
| 37 | files that another owner keeps for himself |

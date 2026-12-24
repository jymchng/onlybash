# Card #286: old conversations are deleted after the days you set

Real binary of this branch in tmux with the stand-in model, in a temporary home.
`.txt` is the plain screen, `.ansi` the same with colours (`cat` it).

Five conversations: one stays open in a first terminal, four come from
`onlybash -p`. After 03 the daemon was stopped, all dates were moved back 30 days
in its files by a script, the clock record was set to "watched for three days",
and one transcript was cut off in the middle. Then the daemon started again. It
cleans up two minutes later.

| File | Shows |
| --- | --- |
| 01 | `onlybash cleanup --dry-run` without the setting: nothing is ever deleted |
| 02 | `config set cleanupPeriodDays 0` is refused; with 7, nothing goes for a day |
| 03 | a conversation pinned in the hub with ctrl+t |
| 04, 05 | the list a month later, at 100 and 60 columns: three to delete, the pinned and the damaged one kept. The first terminal has not come back to the new daemon yet |
| 06 | after the cleanup: two are gone, the pinned and the damaged one stay. The open one is no longer old, because its terminal came back; last line: the daemon's log |
| 07 | the open conversation goes on |
| 08 | the hub: the pin is still there after the restart |

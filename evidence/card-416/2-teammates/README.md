# Card #416, part 2: teammates

The real program in tmux with a stand-in model and
`ONLYBASH_EXPERIMENTAL_AGENT_TEAMS=1`, at 100 and 60 columns, as text and with
colours (`.ansi`). The project's path is replaced by `/tmp/demo`.

| State | Typed | Seen |
|---|---|---|
| `1-ann-works-bob-is-idle` | `Start a team: ann writes the parser, bob tests it.` | Ann has task 1, bob has answered and is idle |
| `2-ann-woke-bob` | Nothing | Ann completed task 1 and wrote to bob, who took task 2 |
| `3-select` | Down, Down | Ann is selected |
| `4-the-person-writes-to-ann` | Enter, a question | Her conversation, and her answer |
| `5-continued-without-the-team` | `/quit` while bob works, `onlybash --continue` | Bob was stopped, his task is free, the list is there |
| `6-five-idle` | `Start five helpers.` | Three rows and `2 idle agents` |
| `7-opened` | Down to that row, Enter | All five |
| `8-ann-asks` | Manual mode, `Let ann make a file.` | Her prompt appears at the lead |
| `9-ann-stopped` | Down to ann, x | Her command is gone, task 1 is free, she can still be written to |

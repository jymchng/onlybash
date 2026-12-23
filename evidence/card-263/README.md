# Session hooks (card #263)

Screens of the real program in tmux, with a stand-in model on localhost and a
temporary home. `.txt` is the plain screen; `cat` the `.ansi` file for colours.
`00` is commit 8033ed7, before the change; the others are this branch.

The user settings hold one hook for each of the four events, a script that
writes the event to a log. It can be told to wait, fail or hang.

| File | Typed | Shows |
| --- | --- | --- |
| 00 | `/hooks`, Enter | before: the events are "unsupported, does not run" |
| 01 | (start) | after: the hooks wait for an approval; nothing ran |
| 02 | `/hooks`, Enter | the same page as 00: the hooks can be approved |
| 03 | `hello` | 60 columns: the first prompt waits for a slow SessionStart hook |
| 04 | `/clear` | a SessionEnd hook that failed says why; the new conversation goes on |
| 05 | (resize) | the same at 60 columns |
| 06 | `/compact` | a PreCompact hook stopped it, with its reason |
| 07 | `/compact` | not stopped any more: compacted |
| 08 | ctrl+c twice | a SessionEnd hook that hangs is stopped after 1.5 seconds |

What the hooks wrote in that run:

    SessionStart startup
    SessionEnd clear
    SessionStart clear
    PreCompact manual          (stopped)
    PreCompact manual
    SessionStart compact
    SessionEnd prompt_input_exit
    SessionStart resume        (started again with --continue)
    SessionEnd other           (terminal closed)

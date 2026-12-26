# Card #427: `/tasks` with reminders, the goal and copies; the agent stops a subagent

The binary of this branch in tmux, with a stand-in model on this machine, 100 x 30
and 60 x 30. `.txt` as read, `.ansi` with colours (`cat` it).

Before the first screen these were typed: a prompt that has the model call `reminder`,
a `/loop` whose model says when it goes on, `/fork hello again`, `/fork`, a prompt that
has it start the subagent "read the parser" (which runs `sleep 300`), and
`/goal the tests pass`.

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `/tasks` | the subagent, the reminder, the loop, the goal and the copy that waits |
| 02 | | the same at 60 columns |
| 03, 04 | `↓`, `x` | the question, with No marked, at 100 and at 60 columns |
| 05 | `y` | the reminder is gone |
| 06 | `↓` `↓` `x` | the question for a copy |
| 07 | `↑` Enter, then End, Enter | the copy is stopped; both copies are under Earlier |
| 08 | on the goal, `x` | the question for the goal; `y` cleared it |
| 09 | a prompt: call `kill_shell` with `tsk_nobody` | refused, and the subagent runs on |
| 10 | a prompt: call `kill_shell` with `read the parser` | the subagent is stopped, and the same turn hears of it |

# Card #416, part 1: one task list for a conversation and its agents

The real program in tmux with a stand-in model, at 100 and 60 columns, as text
and with colours (`.ansi`). The project's path is replaced by `/tmp/demo`.
`after` runs with `ONLYBASH_EXPERIMENTAL_AGENT_TEAMS=1`, `off` without it, where
nothing changes.

| State | Typed | Seen |
|---|---|---|
| `1-claimed-by-a-subagent` | A prompt whose answer makes three tasks and starts an agent | The agent has task 1. It also tried task 2, which waits for 1, and was refused |
| `2-the-lead-tries-the-same-task` | `Take task 1 yourself.` | `task 1 is in progress with explorer-…` |
| `3-ctrl-t` | Ctrl+T | The list is hidden; the next Ctrl+T shows it |
| `4-agent-stopped` | Ctrl+X Ctrl+K | Task 1 is free again |
| `5-continued` | `Task 1 is done.`, `/quit`, `onlybash --continue` | The list is there, task 2 waits for nothing any more |
| `off-1-todos-as-before` | A prompt whose answer calls `todo_write` | The agent's own list, hidden between turns as before |

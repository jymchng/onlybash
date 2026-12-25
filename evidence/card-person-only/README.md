# What only the person may do, the agent can't do in any mode

The real program in tmux at 100 and 60 columns, as plain text (`.txt`) and
with colours (`.ansi`), with a stand-in model and a made-up home. The agent's
commands run in bypass mode.

| Screen | What it shows |
|---|---|
| `01-*` | `onlybash hooks approve` run by the agent: nothing changes, and it says what the person can run |
| `02-*` | the agent asks the daemon to delete a conversation: 422, it stays |
| `03-*` | the agent's own `onlybash -p --no-session-persistence` works and cleans up after itself |
| `04-*` | the person runs `onlybash hooks approve` in a terminal: asked as before |

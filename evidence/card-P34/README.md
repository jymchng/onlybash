# Hooks that call an MCP tool or ask a model, and asyncRewake

The real binary in tmux, with a temporary home, a stand-in model and a small MCP server.

- `01-the-approval`: what `onlybash hooks approve --user` shows before anything runs: server, tool, input, prompts.
- `02-…`: an `mcp_tool` hook refuses a command; then the `Stop` prompt hook says that no tests ran, and the agent goes on.
- `03-…`: a `PreToolUse` prompt hook says no: the command does not run and the turn ends.
- `04-…`: an `asyncRewake` check fails after the turn: the person sees why, and the agent starts a turn (also at 60 columns).

`.txt` is the screen as read, `.ansi` the same with colours (`cat` it).

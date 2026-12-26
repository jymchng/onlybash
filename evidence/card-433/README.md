# Card #433: a server written out in an agent's file

The real binary in tmux, with a stand-in model and a small MCP server on standard input and
output that notes when it starts and ends. The project's file `.claude/agents/dev.md` writes the server `db` out.

Each screen at 100 and at 60 columns, `.txt` as read and `.ansi` with colours:

1. The start says that a server waits for an approval.
2. The agent `dev` works without it.
3. The server's log does not exist: nothing was started.
4. `/mcp` lists it as `agent:dev:db`.
5. Its page has all that an approval covers, also where the command line is cut off.
6. Approved. The list does not start it.
7. `dev` has the server's tool and calls it.
8. The log: it started for the agent and ended with it.
9. The file has another argument now, and the approval is asked for again.

# A server that never answers (card #471)

The real program in tmux with a stand-in model, at 100 and 60 columns. The user's settings have one MCP
server, `sleep 600`; the daemon is started anew. `before-*` is dev, `after-*` the change; `walk.sh`
is the script. `.txt` is the screen as read, `.ansi` with its colours.

1. nine seconds after the first prompt: before, still no answer; after, answered
2. the second prompt, which does not wait at all
3. `/mcp`: before it said "Checking servers…" for up to half a minute (from the code, not captured)
4. the server's page

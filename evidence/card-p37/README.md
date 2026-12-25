# Card P37: skills of MCP servers, WebSocket, import, `mcp serve`

The real program in tmux with a stand-in model and a stand-in MCP server over WebSocket on
this computer. The server has two skills; one has no digests for its files. Each screen is
there as `.txt` and, with colours, as `.ansi`.

| File | What it shows |
| --- | --- |
| `01-a-websocket-server-with-a-skill` | `mcp add-json` with `type: ws`, and `mcp get`: the token is `***`, the skill without digests is left out |
| `02-import-from-claude-desktop` | The choice, one server added, and the name with a space left out |
| `03-menu` | `/docs` in the prompt box |
| `04-asked-before-loading`, `05-asked-before-loading-60-columns` | The question before the agent loads the skill, at 100 columns and after a resize to 60 |
| `06-loaded-and-a-file-of-it` | After "don't ask again": the skill and a file of it. Its `` !`command` `` did not run |
| `07-not-asked-again-for-this-version` | The next use |
| `08-typed` | `/docs:pdf other.pdf`, typed |
| `09-skills`, `10-skills-60-columns` | `/skills` |
| `11-mcp-serve.txt` | A client of `onlybash mcp serve`: a command that runs, one that a deny rule names, a dangerous removal |

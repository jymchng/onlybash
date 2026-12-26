# Card #431: a variable that is not set; long results of MCP calls

The real binary in tmux, with a stand-in model and a small stdio server of two tools. `before` is
`dev` before this card. `.txt` is the plain screen, `.ansi` the same with colours (`cat` it).

The server `docs` has `"env": {"DOCS_REGION": "${DOCS_REGION}"}`, and the variable is not set.

| File | Shows |
| --- | --- |
| 01, 02 | before: the server does not start (`/mcp`, `onlybash mcp list`) |
| 03 | `/mcp`: it runs, and the variable is named |
| 04 | its page, 60 columns |
| 05 | `onlybash mcp list` |
| 06 | `onlybash doctor` (the part about MCP), 60 columns |

A call that went to the background (`ONLYBASH_MCP_AUTO_BACKGROUND_MS=500`). The stand-in says how much
it was sent, and opens the file if one is named.

| File | Shows |
| --- | --- |
| 07 | before, 300,000 characters: 65,877 reach the model, the end is lost, no file is named |
| 08, 09 | after, at 100 and 60 columns: 2,358 reach it, with the path of a file that holds all |
| 10 | a tool with `anthropic/maxResultSizeChars` 200000 and a result of 150,000: it arrives whole |

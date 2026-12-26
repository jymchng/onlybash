# Card #435: a long MCP result that the agent waited for; variables that are held back

The real binary in tmux, with a stand-in model and two servers. `before` is `dev` before this card.
`.txt` is the plain screen, `.ansi` the same with colours (`cat` it). The stand-in says how much it was
sent, and opens the file if one is named.

| File | Shows |
| --- | --- |
| 01 | before, 300,000 characters: 32,979 reach the model, as an error; the middle and the end are lost |
| 02, 03 | after, at 100 and 60 columns: 2,213 reach it, with the path of a file that holds all |
| 04 | a tool with `anthropic/maxResultSizeChars` 200000 and a result of 150,000: it arrives whole |

The server `web` has `"headers": {"Authorization": "Bearer ${NPM_TOKEN}"}`, and the variable is set. The
stand-in answers 401, as a server does that gets no token.

| File | Shows |
| --- | --- |
| 05 | before: only the failed login |
| 06, 07 | `/mcp` and the server's page name the variable, 60 columns |
| 08 | `onlybash mcp list` |

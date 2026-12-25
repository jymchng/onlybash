# Card P40: an MCP server that has only revision 2026-07-28

The built program in tmux, with a stand-in model that calls the tool it is told to, a
throwaway home folder, and a stand-in server over stdio that refuses the old handshake.
Before, such a server failed with `this server speaks only MCP 2026-07-28`.

| File | Shows |
| --- | --- |
| `01-question` | the server ends the call with a question, which opens as usual |
| `02-call-goes-on` | the call was sent again with the answer and the server's own note (`s1`) |
| `03-tool-added` | a tool that the server added is there for the next request |
| `04-server-page` | `/mcp`: the revision as `Protocol` |
| `05`, `06` | the question and the page at 60 columns |

`.txt` is plain, `.ansi` has the colours (`cat` it).

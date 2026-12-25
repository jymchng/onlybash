# Card P42: MCP tools load when needed, and the model hears of a failed server

The built program in tmux at 100 and 60 columns, with a throwaway home, a stand-in model with fixed
answers and two servers: `modern`, a stand-in over stdio, and `broken`, whose command does not exist.
`"env": {"ENABLE_TOOL_SEARCH": "true"}` in the settings. This shows the way of a call and the screens,
not how a real model chooses.

| File | Shows |
| --- | --- |
| `question-names-the-tool-itself` | the model called `mcp`; the question is about `mcp__modern__greet` |
| `called-by-name` | the call and its result look like those of a tool sent whole |
| `a-server-that-failed` | a call to `broken` is told why it is not there |
| `context-all` | `/context all` says that the tools are loaded when needed |

In the requests of the run, this line came once, with the first message, and in no later one:

    MCP server broken is not connected: its command was not found. Its tools are missing. If the task needs them, tell the user, who finds more in /mcp.

## Tokens in every request

Three usual servers, asked for their tools on 25 December 2026; tokens are bytes / 4, as in `/context`.

| Server | Tools | Sent whole | Sent by name |
| --- | --- | --- | --- |
| `@modelcontextprotocol/server-filesystem` | 14 | 2,150 | 61 |
| `@modelcontextprotocol/server-github` | 26 | 4,164 | 124 |
| `@playwright/mcp` | 25 | 5,034 | 123 |
| all, with the tool `mcp` | 65 | 11,349 | about 630 |

The first use of a tool by name costs one or two more requests, and at most 450 tokens for one schema or
725 for the list of a server here. With `ENABLE_TOOL_SEARCH=auto` the three stay
whole at a window of 200,000 tokens (5.7%), and go by name from 113,000 tokens down. The `modern` server alone, with its one tool, is 117 tokens whole and 714 by name.

How often a real model's calls succeed by name is in [card-p42-by-name](../card-p42-by-name/README.md).

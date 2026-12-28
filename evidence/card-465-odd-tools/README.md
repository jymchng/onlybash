# Card #465: one MCP tool with an odd schema does not stop every request

Dev 7d4a5b1e with this change (`after-100/`, `after-60/`: columns) and the same without its Go files (`before-100/`). `walk.sh` ran in a throwaway home.
`odd.py` is a server on stdio with a good tool, one with `anyOf` at the root of its schema and one with a property `$filter`; its tools are sent whole
(`"toolLoading": "eager"`). `api.py` is a stand-in for the Anthropic API that refuses what the public pages say that the API refuses. The API itself was not asked.

| Typed | Before | After |
| --- | --- | --- |
| `hello` (01) | error 400 | an answer |
| `find it` (02) | error 400 | the tool with `anyOf` is called, and the server gets both arguments |
| `/mcp`, Enter (03, 04) | 3 tools, nothing wrong | the tool that is left out, with the reason |
| `onlybash mcp list`, with one more tool whose schema is a text (05) | the server failed | the server works, both tools are named |

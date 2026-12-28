# MCP tools that only read

`walk.sh` with a stand-in model and a small MCP server (no key, no network); `query` has `readOnlyHint` and takes 2 seconds, `write` has no hint.

- 01: three queries, a write and a query in one answer take 4 seconds, not 8: the three run at once, the write waits for them.
- 02: the server ends during a query: the call is made again over a new connection, and nothing is seen of it.
- 03: the server ends during a write: the error says that the call may have been done.

`before-100` is the same walk with dev: 8 seconds, and 02 and 03 end with "server closed its output".

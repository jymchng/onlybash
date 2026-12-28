# `readOnlyHint` and `idempotentHint` of MCP tools

Read on 2026-12-28 from the public page `mcp` (card #468).

- Claude Code runs calls of tools with `readOnlyHint` at the same time.
- When the connection breaks during a call, one with `idempotentHint` is sent once more; for others the result is an error.

Here the hint changes the order and speed, never a permission. A call about which somebody could be asked, or that auto mode's judge reads,
runs alone, so that questions come one after the other and see the calls before them finished. `readOnlyHint` implies that a call
can be repeated. The error of a call without a hint says that the call may have been done. Two calls of one conversation at the same time can both make
the server ask a question: on a connection that does not say which call a question is from, it is shown when all open calls are of one
conversation, one question after the other.

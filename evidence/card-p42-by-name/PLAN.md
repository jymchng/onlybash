# Plan: do calls by name succeed as often? (fixed before the first request)

**Question.** Is a tool that a model reaches by name, through the tool `mcp`, used as well as one whose
schema is in every request? If so, `ENABLE_TOOL_SEARCH` gets Claude Code's default, `true`.

**Set-up.** `onlybash -p` with the model gpt-6-luna behind a gateway; a new conversation for each run, one run at a
time. The tool lists are the real ones of `@modelcontextprotocol/server-filesystem`, `@modelcontextprotocol/server-github`
and `@playwright/mcp` (65 tools). The answers come from local stand-ins that start fresh for each run, so nothing real
is read or written. Bash, the web tools and subagents are taken away, so that no task can be solved around the servers.

**Tasks.** The twelve in `tasks.py`, four for each server. No prompt names a tool. The same prompts for both kinds:
*whole* (`ENABLE_TOOL_SEARCH=false`) and *by name* (`true`). The order alternates.

**Counted for each run**

- *right tool*: one of the tools listed for the task was called;
- *valid at the first try*: the first call to it fits its schema;
- *solved*: the answer has the expected text, or the server has the expected state afterwards;
- requests to the model and input tokens, as `-p` reports them.

**Steps**

1. Each task 3 times per kind: 72 runs, 36 per kind.
2. Only if by name solves two to four fewer than whole: each task 2 more times per kind, 48 more runs.

**Decision**

- By name solves at most one task fewer, over the runs that were made, and no server is clearly worse (two or more fewer for
  one server): the default becomes `true`.
- Five or more fewer after step 1, or two or more fewer after step 2: the default stays `auto`, with the numbers in `docs/parity.md`.
- One server is clearly worse while the sum is not: step 2 is made as well.

A run that fails because of the gateway is repeated and noted. A 429 ends the measurement.

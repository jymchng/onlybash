# What a command inherits in Claude Code

Read 2026-12-24 from https://code.claude.com/docs/en/tools-reference,
/hooks and /env-vars, and the public changelog. No product code was read.

| Claude Code says | OnlyBash |
| --- | --- |
| Bash "Executes shell commands in your environment" (tools-reference) | commands inherit the environment |
| "A hook process inherits the parent environment. Claude Code removes variables from it", among them `OTEL_*` and `CLAUDE_CODE_OAUTH_TOKEN` (hooks) | hooks keep their short list; `OTEL_*` and `CLAUDE_CODE_*` never reach a command |
| `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`: "Set to `1` to strip credentials from the environments of the subprocesses Claude Code starts, such as Bash commands, hooks, and stdio MCP servers. The scrub recognizes a credential by its variable name or its value, and it leaves GitHub tokens and proxy settings in place" (env-vars) | always on for commands. Commands had no environment before, so nobody loses a key they relied on |
| The table "What the subprocess environment scrub removes" (env-vars) | each row is a case in `internal/sandbox/env_test.go` |
| "A secret whose variable name and value don't look like a credential: Leaves it in place" | the same, except those the settings name (`apiKeyEnv`, `tokenEnv`) |
| On Linux the scrub "also runs Bash subprocesses in an isolated PID namespace so they can't read host process environments through `/proc`" | not done: a command run as you can read `/proc/PID/environ` of your processes, as before |

Taken out by OnlyBash beyond that: variables that make a shell read a line
otherwise than the permission checks did (`CDPATH`, `BASH_ENV`, `SHELLOPTS`,
exported functions), and `GIT_DIR` and the like, since one background service
works for many repositories.

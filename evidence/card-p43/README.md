# Card P43: variables and first messages from hooks

A stand-in model and MCP server on this machine; the real binary in tmux at 100 and 60 columns.

1. A `SessionStart` hook wrote `export NODE_ENV=development` to `CLAUDE_ENV_FILE`; a later command has it.
2. After `/cd` a `CwdChanged` hook sets `FOLDER`.
3. A `SessionStart` hook returns `initialUserMessage`: `-p` begins with it, and the prompt follows; `-p` without a prompt has the hook's message alone.

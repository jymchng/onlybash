# What a hook's answer can change

Read on 2026-12-28 from the public page `hooks` (card #468).

- `PermissionRequest`, `behavior: allow`: `updatedInput` takes the place of the arguments, and deny and ask rules see the new ones.
  `updatedPermissions` is a list of `addRules`, `replaceRules`, `removeRules`, `setMode`, `addDirectories`, `removeDirectories` with a
  `destination`: `session`, `localSettings`, `projectSettings`, `userSettings`.
- `updatedMCPToolOutput`: the older name of `updatedToolOutput`, for MCP tools. With both, the newer one counts here; the page does not say.
- `sessionTitle` of `UserPromptSubmit`: as `/rename`. `suppressOriginalPrompt`: leaves the prompt out of the message about a block.

Stricter here, because an approved hook is a program that runs unseen: nothing goes to `projectSettings` (other people read that file, and
Claude Code writes it); bypass mode never, not only when the session was started without it; `deny` and `ask` rules stay in the files;
no rule that would let the agent approve hooks or leave the sandbox. Each change, and each one refused, is a line in the conversation.

## `permissionDecision: "defer"`

For programs that run `claude -p`: the turn ends with `stop_reason: "tool_deferred"`, `deferred_tool_use` names the call, and `--resume`
without a prompt fires `PreToolUse` for it again. One call waits at most, others are refused with "make it again". In a terminal the call
goes through the normal checks.

Different here: a prompt always drops the call. There, a prompt is refused while the call's tool is missing, until
`CLAUDE_CODE_DROP_UNAVAILABLE_DEFERRED_TOOL=1`; here nobody has to set a variable to go on with a conversation, and the agent knows from the
result that the call was not made.

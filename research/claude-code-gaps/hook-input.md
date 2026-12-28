# What the input of a hook says beyond the call

Read on 2026-12-28 from the public pages `hooks` and `agent-sdk/typescript` (card #468).

- `mcp_server` (`name`, `source`) with every tool event of an MCP tool. A plugin's server has no key of its own for the plugin here:
  the name says it (`plugin:NAME:SERVER`), as there.
- `permission_suggestions` are the same entries as `updatedPermissions` takes. The page says that the list is no copy of the dialog.
  Here it is one rule at most, the one that "don't ask again in this project" would save, so a hook that sends it back does what the
  person could have done. No suggestion where the prompt offers no such rule.
- A command that ends with an exit code is a failure for `PostToolUseFailure`; its `error` begins with `Exit code N`. Until this card
  it was `PostToolUse` here, so a hook for failed tests never ran. `grep`, `diff` and the like with 1 are no failure.
- `is_interrupt` is true there for an abort inside a tool. A call that a person stopped fires no hook, there and here, so it is always
  `false` here.
- `background_tasks` and `session_crons` belong to the conversation, for `SubagentStop` too. Texts are cut after 1,000 characters.
- `transcript_path` of `SubagentStop` is the main conversation's; `agent_transcript_path` the subagent's.
- `session_title` of `UserPromptSubmit`: only a name that somebody gave, not one that OnlyBash made up from the first prompt.

Not here: `server` and `tool` of an MCP task, because the list of tasks does not keep them.

# Claude Code's small flags, compared with ours (24 December 2026)

Sources: <https://code.claude.com/docs/en/cli-reference>, `/hooks`, `/headless` and
`/debug-your-config` of the same site. Nothing was run; the installed program was not read.

| Flag | Claude Code | OnlyBash (card P18) |
| --- | --- | --- |
| `--safe-mode` | the person's own additions off; sign-in, model, tools and permissions stay; some managed settings stay | the same; managed hooks and a managed status line stay |
| `--init`, `--init-only`, `--maintenance` | `Setup` hooks with the matcher `init` or `maintenance` before `SessionStart` | the same; a hook needs its approval first, and `--init-only` needs a provider that is set up |
| `--include-hook-events` | all hook events in stream-json; `Setup` and `SessionStart` always | the same without `hook_progress`, and without the hooks of subagents |
| `--forward-subagent-text` | text and thinking of subagents as messages with `parent_tool_use_id` | text, tool calls and results; no thinking |
| `--permission-prompts none` | what would ask is denied | the same |
| `--append-subagent-system-prompt[-file]` | `-p` only; not for a forked subagent | the same |
| `--betas` | `anthropic-beta`, `-p` only | the same, with the providers that speak Anthropic's API |
| `--bg --exec` | a command without a conversation in the background | missing: the agents view has no row for one |

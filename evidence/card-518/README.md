# Claude Code's changelog and documentation, read again on 29 December 2026 (card #518)

Public pages only. The newest version in the changelog is still 2.1.358 (24 December), the one that
docs/parity.md named already. Read entry by entry: 2.1.353 to 2.1.358; of 2.1.341 to 2.1.352 what was
added and changed. Every name of a setting, flag, command, tool and key in the pages was looked for in
docs/parity.md and in the source.

## What is new, do we have it, how often would a person miss it

| Since | What | On 29 December | Missed |
| --- | --- | --- | --- |
| older | `sandbox.excludedCommands`; 2.1.345: `allowManagedExcludedCommandsOnly` | no effect, named at the start; built in #933 | by whoever uses Docker with the sandbox on |
| 2.1.345 | what the model planned in the same reply after a question does not run | it ran; built in #935 | seldom, but then it hurts |
| 2.1.341 | `customHeadersHelper` | ignored; built in #934 | behind a company's gateway |
| 2.1.347 | `ID$1` in a skill stays as written | the argument was put in; built in #935 | seldom |
| older | the start warns that a variable turns the prompt cache off | nothing said; built in #935 | seldom |
| 2.1.348 | `Shift+←` at an empty prompt starts a selection, `Ctrl+]` opens the link under it | missing, now in the table | seldom |
| 2.1.345 | `permissions.webFetchAllowRulesSkipAsk` | missing, now in the table | by administrators |
| 2.1.346, 2.1.352 | `sandbox.allowNewRepositories`, `sandbox.network.allowLocalPorts` | for the sandbox of macOS, which OnlyBash does not have | on macOS |
| 2.1.352 | `pluginRedirects` | missing, now in the table | by administrators |
| 2.1.341 to 2.1.358 | 8,000 characters for `/goal`, `Shift+↑`/`↓` for the effort, the warning about a long MEMORY.md, `sandbox.filesystem.ask`, a conversation open twice, tables that scroll, `ctrl+x d`, `attachments` for `UserPromptSubmit`, rules on parameters of MCP tools, `/diff` over several repositories, previews in notifications, the system's reduced motion, `/doctor`'s look at prompts, `mcp get` without secrets | there | |
| 2.1.341 to 2.1.358 | mods, Code Review, cloud sessions, the desktop app, VS Code, self-hosted runners | not for OnlyBash, or P22 and P23 | |

New names of settings, all of Anthropic's own services: `allowMobileSimulatorToolsOutsideSandbox`,
`allowNestedModelAccessUnderForceLogin`, `inferenceIdpOidc`. They were "not known" here; now they are
listed with the other keys that OnlyBash does not use.

## Rows under "same", tried in the built program

v0.8.210 on Linux. `cli.sh` and `cli2.sh` with `model.py` as the model print `cli.txt` and `cli2.txt`; `tui1.txt` and
`tui2.txt` are screens of tmux at 100 columns (`tui2.steps`). In `tui1.txt` the commands from `/permissions` to `/copy` went wrong
as the first repair below says, so they were tried again in `tui2.txt`.

Right (48):

- **Flags**: `-p`, `-c`, `-r` from another folder, `--session-id`, `--append-system-prompt-file`, `--permission-mode`, `--effort`
  and `--setting-sources` with an unknown word, `--json-schema`, `--max-turns`, `--disable-slash-commands`,
  `--debug-file`, `--include-partial-messages`, `--plugin-dir`, `--exclude-dynamic-system-prompt-sections`, `--safe-mode`,
  `--no-session-persistence`, `--version`.
- **Subcommands**: `mcp add`, `list`, `get` (the header is hidden), `remove`; `agents --json`, `auto-mode`, `purge --dry-run`,
  `respawn`, `logs`, `import`.
- **Settings, memory, hooks**: CLAUDE.md with `@import`, rules with `paths`, `claudeMdExcludes`, `availableModels`, `deniedModels`,
  `PreToolUse` with exit 2, `PostToolBatch`, `SessionEnd`, `UserPromptSubmit`; the arguments of a skill.
- **Screen**: `/rename`, `/diff`, `/status`, `/stats`, `/context`, `/skills`, `/memory`, `/goal`, `/copy`, `/export`, `/branch`, `/btw`, `:emoji:`, `!`, `Ctrl+R`,
  `Ctrl+O`, `Shift+Tab`.

Of `respawn`, `import` and `/permissions`, `/hooks`, `/mcp` and `/tasks` only the first screen or the help was looked at.

Wrong, and what became of it:

- `--allowedTools`: the row said that a rule that can match nothing is named. That holds for `deny` and `ask` only, there too. Corrected.
- `/rewind`, `Esc Esc`: letters typed fast over the open list came out of order, `/diff` as `diff/`. Repaired in #935.
- `/btw`, `/recap`: the copy of the conversation that answers was never deleted, and `/list-agents` named it. Repaired in #935.

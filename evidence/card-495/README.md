# Card #495: what "missing" in docs/parity.md means now

The 45 rows that said "missing" were read on 28 December 2026 beside the source (`dev` after v0.8.204)
and Claude Code's public documentation of that day. Its changelog had nothing newer than 2.1.358, so no
row was added for a newer version. One thing was found that no row named: a line break with Shift+Enter,
Alt+Enter or `\` before Enter.

## The missing ones, by how often a person meets them

| | What | Who meets it | |
| --- | --- | --- | --- |
| 1 | Shift+Enter, Alt+Enter, `\`+Enter; `/terminal-setup` | everybody, each day | built |
| 2 | `/restart` (`/update`) | everybody, after each update | built |
| 3 | `alwaysThinkingEnabled`, `MAX_THINKING_TOKENS` | who wants short or cheap answers | built |
| 4 | `/notifications` | who missed the line above the prompt | built |
| 5 | `spellcheck` | who writes long prompts | built |
| 6 | `autoUpdatesChannel`, `minimumVersion` | who wants fewer or older versions | built |
| 7 | `sandbox.credentials.files`, `envVars` | who uses the sandbox with keys in files | built |
| 8 | `MAX_STRUCTURED_OUTPUT_RETRIES` | scripts with `--json-schema` | built |
| 9 | `enableWorkflows` | who copies settings from Claude Code | built |
| 10 | `strictPluginOnlyCustomization` | administrators | built |
| 11 | `/scroll-speed`, `wheelScrollAccelerationEnabled` | who uses the wheel | next |
| 12 | `auto-mode defaults`, `config`, `reset` | who writes rules for auto mode | next |
| 13 | `MessageDisplay` hooks | who changes how answers look | next |
| 14 | `--system-prompt-snapshot` | who works on a system prompt | |
| 15 | `showThinkingSummaries` | depends on what a provider sends | |
| 16 | `/insights`, `/team-onboarding`, `/run-skill-generator` | now and then; each is a long request to a model | |
| 17 | `.mcpb`, `--plugin-url` | who installs from a file or an address; both load what others wrote, so with the safety agent | |
| 18 | `--restricted` | test harnesses | |
| 19 | `defaultShell` | only of use with PowerShell | |
| 20 | `type: agent` hooks | experimental there | |
| 21 | MCP events and channels, `McpEvents` | few servers offer them | |
| 22 | `--teammate-mode`, `teammateMode`, mods | few people, much work | |

## No longer "missing"

| Rows | Now | Why |
| --- | --- | --- |
| `/bug`, `/feedback`, `/voice` and its settings, `/ide`, `--ide`, editor extensions, `/dataviz`, `/agents` | not for OnlyBash | Anthropic's service, extension or text, or removed there |
| `/tui`, `install`, `WaitForMcpServers`, PowerShell, `PushNotification`, `ReportFindings`, `SubagentHandback`, `precomputeCompactionEnabled`, `ANTHROPIC_SMALL_FAST_MODEL`, `enforceAvailableModels` | on purpose | the row names the decision |
| `sandbox.network.strictAllowlist` and others | left alone | they are being built with #765 |

PowerShell stays out: the rules and checks read bash. Reading PowerShell as safely needs a parser of its
language, and without one a tool would run what the checks refuse.

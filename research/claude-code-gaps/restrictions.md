# Restrictions that hold (card P32)

From Claude Code's public documentation (`settings-reference`, `managed-mcp`,
`model-config`, `permissions`), read on 25 December 2026. The installed program was
not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `deniedMcpServers` from every file; `allowedMcpServers` of all files add up | the same, but a repository's list of allowed servers counts only where nobody else has one: a repository may not widen what a person set |
| entries by `serverName`, `serverCommand` or `serverUrl`; with command or address entries a name is not enough | the same |
| managed servers skip the list of allowed ones, not the denials | the same |
| `allowManagedMcpServersOnly` | the same |
| `maxEffortLevel`, per model in `modelSettings`; the lowest of all files; `max` is no limit | the same. Without a level asked for, OnlyBash does not know every provider's default: it sends the limit where the default may be above |
| `allowManagedPermissionRulesOnly` drops rules of other files, `--allowedTools` and `allowed-tools`; `--disallowedTools` stays | the same, and for `--plugin-dir` too |
| `strictKnownMarketplaces`, `blockedMarketplaces`, before any download | the same for the sources OnlyBash knows; also for a plugin from an address of its own, which Claude Code does not have |
| the read block refuses the file tools, asks about commands, and hides folders in the sandbox | refuses the file tools and commands that name such a file; the sandbox has its own `denyRead` |
| the write block is about the file tools; settings files are refused everywhere | commands too, since OnlyBash's agent changes files with them |
| `requiredMaximumVersion` | without effect, and now named at the start |

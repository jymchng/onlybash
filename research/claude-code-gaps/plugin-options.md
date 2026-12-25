# Options and parts of plugins (card P11)

Read on 2026-12-25 in Claude Code's public documentation: plugins,
plugins-reference, plugin-marketplaces, discover-plugins, plugin dependencies,
the plugin command reference and settings.

| Claude Code | OnlyBash |
| --- | --- |
| `userConfig` is asked for when a plugin is switched on | asked for after the review |
| plain values in `pluginConfigs`, from the user or managed settings; sensitive ones in the keychain or a credentials file | the same settings; sensitive ones in `~/.onlybash/plugins/options.json`, mode 0600 |
| `${user_config.KEY}` in servers, hook `args`, skills and agents, where a sensitive one is a placeholder; refused in shell hooks and `headersHelper` | the same |
| `CLAUDE_PLUGIN_OPTION_KEY` for hooks | the same |
| dependencies are installed without a question of their own | one review and one question name them all: nothing runs that nobody read |
| the newest git tag that fits a version range is looked for | only the version the marketplace offers is compared |
| switching a plugin on switches on what it needs | `plugin list` says what is missing |
| `/reload-plugins`, with `--force` when the prompt cache would be lost | plugins are read for every turn; the command says what changed |
| `npm`, `archive` and `command` entries | refused, with the reason |

# Plugins

A plugin is a folder that bundles skills, slash commands and MCP servers under
one name. OnlyBash reads Claude Code's plugin format, and Codex's, so existing
plugins and marketplaces work as they are.

## Install one

```sh
onlybash plugin install ./my-plugin                  # a folder
onlybash plugin install acme/tools                   # GitHub; acme/tools@v2 for a tag or branch
onlybash plugin install https://git.example/x.git#v2 # any repository, https or ssh
```

From a marketplace, which is a repository that lists plugins:

```sh
onlybash plugin marketplace add anthropics/claude-plugins-official
onlybash plugin marketplace list claude-plugins-official
onlybash plugin install commit-commands@claude-plugins-official
```

OnlyBash fetches the plugin, shows what it adds and **every command it would
run or address it would connect to**, and asks. Nothing from the plugin runs
while it is fetched, and nothing is installed until you answer `y`. There is no
flag that answers for you, so install and update need a terminal.

In the TUI, `/plugin` lists the plugins (space switches one on or off, `u`
updates it) and `/plugin install SOURCE` installs one.

## Use it

Everything is named after the plugin:

| In the plugin | In OnlyBash |
| --- | --- |
| `skills/review/SKILL.md` | `/tools:review`, and the model can load it |
| `commands/db/migrate.md` | `/tools:db:migrate` |
| server `db` in `.mcp.json` | `plugin:tools:db` in `/mcp`; its tools match the rule `mcp__plugin_tools_db__*` |

A running session has the change from its next turn.

## Scopes

`--scope` says where a plugin is on; `enabledPlugins` in that settings file
records it.

| Scope | File | For |
| --- | --- | --- |
| `user` (default) | `~/.onlybash/settings.json` | you, every project |
| `project` | `./.onlybash/settings.json` | this project; commit it to suggest the plugin to others |
| `local` | `./.onlybash/settings.local.json` | you, this project |

A repository's settings only suggest a plugin or a marketplace. `onlybash plugin
list` shows the suggestion; the plugin is installed and switched on when you
say so. They can switch one off in their folder.

```sh
onlybash plugin disable tools
onlybash plugin enable tools --scope project
onlybash plugin uninstall tools            # --keep-data keeps its data folder
```

## Update

`onlybash plugin update [NAME]` fetches the newest version, shows which commands,
programs and instructions changed, and asks again. Plugins never update by
themselves.

## Where things are

Under `~/.onlybash/plugins`: `installed.json` (what you approved: source, commit
and a hash of every file), `cache/` (the copies that run) and `data/` (what
plugins keep, `${CLAUDE_PLUGIN_DATA}`). The copy is checked before every use. If a
file in it changed, the plugin is not loaded and `plugin list` says which file;
`plugin update` puts it right.

## Write one

```
my-plugin/
  .claude-plugin/plugin.json      {"name": "my-plugin", "version": "1.0.0", "description": "…"}
  skills/review/SKILL.md
  commands/about.md
  .mcp.json                       {"mcpServers": {"db": {"command": "${CLAUDE_PLUGIN_ROOT}/db.sh"}}}
```

```sh
onlybash --plugin-dir ./my-plugin      # use it from the folder, without installing
onlybash plugin validate ./my-plugin   # also checks a marketplace folder
```

`${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_PLUGIN_DATA}` and `${CLAUDE_PROJECT_DIR}` work in
server definitions and in Markdown.

## Not supported yet

- **Agents and hooks** are shown before you install and are not used.
- Options a plugin asks for (`userConfig`): only their defaults are used. A
  server that needs one without a default is not started.
- `cwd` and `headersHelper` of an MCP server; `.mcpb` bundles.
- Language servers, monitors, output styles, themes, workflows, `bin/`.
- Marketplace entries of type `npm`, `archive` or `command`.
- `` !`command` `` in a command file is passed to the model as text, not run.
- Dependencies are listed for you to install.

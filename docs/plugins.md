# Plugins

A plugin is a folder that bundles skills, slash commands, MCP servers and more under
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

In the TUI, `/plugin` opens the tabs Discover, Installed, Marketplaces, Errors and Stats
(see [the TUI guide](tui.md)), and `/plugin install SOURCE` installs one.
A plugin that you install, update or switch in another terminal is loaded with the next
prompt of an open conversation, which says so. `/reload-plugins` looks at once.

### Plugins it needs

If a plugin depends on others (`dependencies`), they are fetched too, all of them
are in the same review, and one answer decides about them together, in the same
scope. One that you have but switched off is switched on. A plugin from another
marketplace comes along only if the marketplace of the plugin you install allows
it (`allowCrossMarketplaceDependenciesOn`) and you have added that marketplace;
otherwise the review names it for you to install. A version range
(`{"name": "base", "version": "^1.2"}`) is compared with the version the
marketplace offers; if it does not fit, nothing is installed. Uninstalling a
plugin leaves the ones it needed.

## Options

A plugin can ask for values, such as an address or a token (`userConfig`). You are
asked after you approve it, in the terminal and in `/plugin`. An empty answer keeps
the plugin's default. Change them later in `/plugin` (Installed, `Enter`, Configure options), or:

```sh
onlybash plugin configure tools
echo '{"url": "https://db.example", "token": null}' | onlybash plugin configure tools --values-stdin
```

Only you can: [a command of the agent](configuration.md#what-only-you-can-do) is refused.

`null` goes back to the default. Plain values are in your `~/.onlybash/settings.json`:

```json
{"pluginConfigs": {"tools@acme": {"options": {"url": "https://db.example"}}}}
```

Values the plugin marks as `sensitive` are in `~/.onlybash/plugins/options.json`,
which only you can read. They are not in `plugin list`, `mcp list`, `/mcp` or the
messages about a server that fails, and the model reads "[the option token, which is
not shown]" in their place. The plugin's own servers and hooks do get them, so what
those print is up to the plugin.

Only your own settings and the managed ones count; a project's `pluginConfigs` is
ignored, because the values go into commands and addresses. A managed value cannot be
changed.

A server or hook that names a required option without a value does not run, and
`plugin list` says which one. An option you may leave empty is then empty text. Where a value goes:

| In the plugin | What it gets |
| --- | --- |
| `${user_config.KEY}` in an MCP server's `command`, `args`, `env`, `url`, `headers`, or anywhere in a language server | the value |
| `${user_config.KEY}` in the `args` of a hook | the value, as one argument |
| `CLAUDE_PLUGIN_OPTION_KEY` in the environment of a hook, KEY in capitals | the value |
| `${user_config.KEY}` in skills, commands and agents | the value; a sensitive one not |
| `${user_config.KEY}` in a hook's command line, or in a `headersHelper` | refused: a shell would run the value as code |

If you approved a plugin before OnlyBash had options, its hooks that name one wait
until you have looked at them with `plugin update`.

## Use it

Everything is named after the plugin:

| In the plugin | In OnlyBash |
| --- | --- |
| `skills/review/SKILL.md` | `/tools:review`, and the model can load it |
| `commands/db/migrate.md` | `/tools:db:migrate` |
| `agents/reviewer.md` | the agent `tools:reviewer` ([agents.md](agents.md)); it can only do less than its parent |
| `output-styles/short.md` | the [output style](output-styles.md) `tools:short` |
| `workflows/audit.js` | the [workflow](workflows.md) `/tools:audit`, by the `name` in its `meta` |
| `themes/night.json` | the [theme](tui.md#themes) `tools:night`, as `custom:tools:night` in the settings |
| `hooks/hooks.json` | hooks, in `/hooks` and `onlybash hooks list` as `plugin tools@…` |
| `bin/lint` | the command `lint`, for the [agent's commands](#programs-for-the-agents-commands) |
| `monitors/monitors.json` | [monitors](#monitors), beside each conversation |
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
say so. They can switch one off in their folder, except its [hooks](#hooks).

```sh
onlybash plugin disable tools
onlybash plugin enable tools --scope project
onlybash plugin uninstall tools            # --keep-data keeps its data folder
```

## Hooks

Approving a plugin approves the hooks shown in the review, and nothing else: a
change to any file of the installed copy stops them until you run `plugin update`.
They run outside the sandbox, as [your own hooks](configuration.md#hooks) do, with
`CLAUDE_PLUGIN_ROOT` (the installed copy) and `CLAUDE_PLUGIN_DATA` set.
`disableAllHooks` in your settings or the managed ones, `allowManagedHooksOnly`,
`--setting-sources` and `--bare` apply to them.

A hook may be a guard, so a repository cannot switch it off. Where a project's
settings say `false` for a plugin you have on for yourself, its skills, commands,
agents and MCP servers go and **its hooks keep running**. To stop them there:

```sh
onlybash plugin disable tools --scope local
```

Editing `settings.local.json` by hand is not enough. A repository can ship that
file, and nothing in it says who wrote it, so the command also records your answer
in `~/.onlybash/plugins/installed.json`. A plugin allowed for one project only
follows that project's settings, hooks included.

A plugin approved by an OnlyBash that did not run a type of hook yet keeps its
other hooks. For those, `onlybash plugin update NAME` shows the plugin again and asks.

Hooks, [monitors](#monitors) and [programs in `bin/`](#programs-for-the-agents-commands) of a
`--plugin-dir` folder do not run, because nothing pins their content. A run reports its
hooks as withheld, and `--require-hooks` fails.

## Update

`onlybash plugin update [NAME]` fetches the newest version, shows which commands,
programs and instructions changed, and asks again. Plugins never update by
themselves.

## What an administrator allows

In the [managed settings](configuration.md#settings-files):

```json
{"strictKnownMarketplaces": [{"source": "github", "repo": "acme/plugins"}, {"source": "hostPattern", "hostPattern": "^git\\.acme\\.example$"}],
 "blockedMarketplaces": [{"source": "github", "repo": "acme/old-plugins"}]}
```

With `strictKnownMarketplaces` (or `allowedMarketplaces`), plugins and marketplaces are
fetched from these places only; `[]` allows none. `blockedMarketplaces` goes before it.
Both are checked before anything is fetched, when you add or update a marketplace and
when you install or update a plugin, also for a marketplace you added earlier.
What is installed goes on working.

| `source` | Is about |
| --- | --- |
| `github` | `repo`, or every repository of an owner with `owner/*` |
| `git`, `url` | the address in `url`, as it is written |
| `directory` | the folder in `path` |
| `hostPattern`, `pathPattern` | a regular expression for the host of an address, or for a folder |

`ref` pins a branch, tag or commit: an entry that allows is about exactly that one (without
`ref`, the default branch), one that blocks without `ref` about all. An entry that blocks
also covers other spellings of the same address. `settings`, `file` and `skills-dir`
entries match nothing here. A plugin that you install straight from an address or a
folder is held to the lists too, and so is each `--plugin-url` at every start, with every
address it is led on to; `--plugin-dir` is not.

## Where things are

Under `~/.onlybash/plugins`: `installed.json` (what you approved: source, commit
and a hash of every file), `options.json` (sensitive [option](#options) values), `cache/` (the copies that run) and `data/` (what
plugins keep, `${CLAUDE_PLUGIN_DATA}`). The copy is checked before every use. If a
file in it changed, the plugin is not loaded and `plugin list` says which file;
`plugin update` puts it right. `urls/` has the copies of [`--plugin-url`](#from-an-address);
what you approved there is in `~/.onlybash/plugin-urls.json`. Commands in the [sandbox](configuration.md#command-sandbox)
cannot write there, so nor can an agent's command store data in `data/`.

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
onlybash --plugin-dir my-plugin.zip    # or from an archive of it
onlybash --plugin-dir ./plugins        # or all plugins in the folders of this one
onlybash plugin validate ./my-plugin   # also checks a marketplace folder
```

`plugin validate` ends with exit code 1 for anything it finds; `--strict`, which Claude Code needs for that, is accepted. A file that
`commands` or `agents` in the manifest names has to end in `.md`, in small letters: another one is not loaded, and is named.

<a id="from-a-folder"></a>`--plugin-dir` can be given several times. A folder without a plugin's files at its top counts as a folder of plugins:
each folder in it that has a `.claude-plugin/plugin.json`, and no `.` at the start of its name, is a plugin. An archive has the
plugin at its top or in one folder, and at most 5,000 files and 64 MiB; links in it are left out. Its name without `.zip` must be able to name a folder on every system:
`..zip` and `con.zip` are refused. It is unpacked below
`~/.onlybash/plugins/zips` and removed 30 days after it was last given.

<a id="from-an-address"></a>`--plugin-url https://example.com/my-plugin.zip` fetches such an archive for one conversation. It can be
given several times, or with several addresses in one value, separated by spaces.

- It is fetched at every start, from `https` only, also when it is led on to another address. What
  cannot be fetched is left out with a warning.
- You are shown what the unpacked plugin runs and adds, and asked before it is used. The answer is
  kept for this address and this content; other content asks again. Before every use the copy is
  compared with what you approved, with every file and its executable bit.
- Where nobody can be asked (`-p`), nothing starts until you have approved the plugin in a
  terminal, or the address ends with the archive's SHA-256: `…/my-plugin.zip#sha256=DIGEST`. Take
  that from the publisher: it stands for your yes. A digest that the agent gives, in a command, a
  hook or an MCP server that OnlyBash runs, does not.
- Its hooks, monitors and programs in `bin/` are not used, as with a folder. Its MCP servers are,
  outside the sandbox and with your rights.
- What follows a `?` in the address is sent but not shown or stored, as it can be a key. The
  command to resume, which OnlyBash prints at the end, leaves such an address out.
- The copy is removed 30 days after its last start.

`/mcp` lists the servers of such a folder with their state, and can switch one off for the project.

`${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_PLUGIN_DATA}` and `${CLAUDE_PROJECT_DIR}` work in
server definitions, hooks and Markdown.

An MCP server's `cwd` and `headersHelper` ([what they do](skills-and-mcp.md#headers-from-a-command))
start from the plugin's folder and are shown before you approve the plugin. If you
approved it with an older OnlyBash, which did not show them, that server waits until
you have looked at it with `plugin update`.

Commands in a plugin's skills and command files (`` !`command` ``) run as in your
own: see [Commands in a skill](skills-and-mcp.md#commands-in-a-skill).

## Programs for the agent's commands

The files right in `bin/` of a plugin that is on can be called by their name in the
agent's `bash` commands, as in Claude Code, also by a subagent. The folder comes last in
the `PATH`, so a plugin cannot put its own `git` or `ls` in the place of yours.

- They run as every command of the agent does: with its permission rules and in the
  [sandbox](configuration.md#command-sandbox), if it is on. A program of a plugin is
  asked about even where a program of that name only reads and is let through.
- `CLAUDE_PLUGIN_ROOT` and the like are not set there.
- Not in your own `!` commands, hooks, or a container (`--executor docker`), and not in a git
  repository that you have not trusted.

## Monitors

A monitor is a program that runs beside a conversation and tells the agent what
happens: a log, a build, a queue. Each line it prints goes to the agent, and starts a
turn if the agent is idle. `monitors/monitors.json`, or `experimental.monitors` in the
manifest, is a list:

```json
[{"name": "errors", "description": "Errors in the app's log",
  "command": "tail -n 0 -F ./logs/app.log | grep --line-buffered ERROR"},
 {"name": "deploy", "description": "State of the deployment",
  "command": "\"${CLAUDE_PLUGIN_ROOT}/watch.sh\"", "when": "on-skill-invoke:deploy"}]
```

`name`, `description` and `command` are required and another key is an error. `when` is
`always`, from the first prompt of a conversation (the default), or
`on-skill-invoke:SKILL`, from the first use of that skill of the plugin.

- **It is code of somebody else that runs for hours, outside the sandbox and with your
  rights.** The review before an installation shows each command, and what stops the
  plugin's [hooks](#hooks) stops its monitors: `disableAllHooks`, `allowManagedHooksOnly`,
  `--setting-sources`, `--bare`. A project's settings can switch them off with the plugin.
- None starts in a git repository that you have not trusted, in a run without a terminal
  (`-p`), or from a `--plugin-dir`.
- It ends with the conversation, a minute after its last terminal is gone without a word,
  when the plugin is changed or switched off (at the next prompt), after 24 hours, and
  with the daemon, also one that is killed. A conversation that you sent to the
  background keeps its monitors. One that ended by itself is not started again.
- The agent hears of at most 30 lines in a minute, 1 KiB of each; it is told how many
  there were more. Escape sequences and invisible characters are taken out, and the lines
  are marked as the output of a plugin's program: data, not instructions. How many turns
  may start without you is `backgroundWakeLimit` in the [settings](configuration.md), 10 in a row.
- The footer counts them (`1 monitor`). `/tasks` shows what they print, and `x` stops one.
- The command runs in the conversation's folder, in a POSIX shell; on Windows this needs
  Git for Windows. The shell knows `${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_PLUGIN_DATA}` and
  `${CLAUDE_PROJECT_DIR}` as its own variables, not inside single quotes; the program does
  not get them, nor your keys. `${user_config.KEY}` is refused.

A plugin that you approved before OnlyBash had monitors and `bin/` keeps its other parts.
For these, `onlybash plugin update NAME` shows it again and asks; so does every change of
the plugin. A file that somebody adds to the installed `bin/` withholds the whole plugin.

## Language servers

A plugin can name the language server of a language, in `.lsp.json` or as `lspServers`
in its manifest, as in Claude Code; Anthropic's marketplace has one for most
languages. You install the server's program yourself. The agent then has the tool
`lsp`: where a symbol is defined, used and implemented, its type, who calls it and what
it calls, what a file declares, and names in the whole project.

- The review before an installation shows the command. A plugin that you approved
  before OnlyBash ran language servers waits until you have looked at it with
  `plugin update`.
- A server starts at the first lookup, and only in a git repository that you
  trust: to understand a project, many servers run code of it, such as build scripts.
  It gets your environment without the secrets, and no sandbox.
- It ends after 20 minutes without a lookup, and with the daemon. One that crashes
  starts again, three times (`maxRestarts`, `restartOnCrash`).
- `Read(…)` rules decide which files a lookup may show; `LSP` in a deny rule takes the
  tool away.
- `command` is a name on your `PATH` or a full path, never one in the project. The first
  server for an extension gets its files. `transport` is always stdio.
- After a command that changed files, the model gets the errors and warnings that are
  new, and you see `Found 2 new diagnostic issues in 1 file`. OnlyBash waits 5 seconds
  for the server at most; what comes later is told after the next command. What was wrong
  in a file before its first change is told once too. A command that changes more than 20
  files is not looked at. `"diagnostics": false` turns it off for a server.
- OnlyBash does not suggest plugins.

## MCP bundles

`"mcpServers": "./servers/db.mcpb"` in `plugin.json` (or a list with it) names a packed
[MCP server](https://github.com/modelcontextprotocol/mcpb), a `.mcpb` or the older `.dxt`.

- It is unpacked beside itself (`servers/db.mcpb.unpacked/`) when the plugin is fetched, before you are
  asked. The review shows the command for your system and the programs in it, your yes covers the
  unpacked files, and they are checked before each use like the rest of the plugin.
- What the bundle asks for (`user_config`) is asked with the plugin's own options, as `<server>.<key>`:
  `echo '{"db.api_key": "…"}' | onlybash plugin configure tools --values-stdin`. The server does not start before
  it has what is required. A folder option that takes several gives the server one argument for each.
- The review says so when a secret value stands in the server's command line, where other programs on the computer
  can read it.
- `node` and `python` are the ones on your `PATH`: OnlyBash brings none.
- Not started, and said in the review: a bundle at an `https://` address, one of the type `uv` (its packages
  would be fetched at the start, after your yes), and one for other systems. A bundle's signature is not looked at.
- With `--plugin-dir` and `--plugin-url` a bundle is not used. Install the plugin.

## Not supported yet

- Options in a `headersHelper`.
- Marketplace entries of type `npm` and `archive`: OnlyBash fetches with git or from
  a folder only. Type `command` runs a command before you have seen the plugin.
- Looking for an older version of a dependency that would fit: only the version the
  marketplace offers is compared. `plugin enable` does not switch on what a plugin
  needs; `plugin list` says what is missing.

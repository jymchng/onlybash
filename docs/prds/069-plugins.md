# PRD-069: Plugins and marketplaces

Status: implemented · Wave: owner request · Depends on: PRD-058 (hooks), PRD-066 (agent files)

Research: [plugins](../../research/plugins/README.md)

The project owner asked for this on 2026-12-22: "Implement plugins like how codex or claude code do it."
That overrides the earlier decision to leave plugins out
([study](../../research/claude-code-features/README.md)). Its reason, supply-chain risk, is what the
design below is about.

## Problem

1. **A set of skills, commands and MCP servers cannot be shared as one thing.** Each is copied by hand
   into `~/.onlybash/skills`, a settings file or `.mcp.json`, and updated by hand.
2. **Existing plugins do not work.** `enabledPlugins` was accepted and ignored
   (`internal/config/claudecode.go`).
3. **There is no way to install code from someone else that shows what it runs.** A project's MCP server
   is approved by name (`internal/config/mcp.go`), not by content.

## Goal

A Claude Code plugin, or a Codex one, installs unchanged from a folder, a git repository or a
marketplace. A person sees everything it would run before it can, and again when that changes.

## Non-goals

- LSP servers, output styles, themes, workflows (all added later), channels, `.mcpb` bundles.
- `npm`, `archive` and `command` sources; automatic updates; installing dependencies.
- A sandbox. An approved plugin's server runs with the person's rights, as any MCP server does.

## Design

### 1. Format

Manifests are tried in this order: `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and a root
`plugin.json` whose `$schema` is agent-plugins.org's. With none, the marketplace entry or the folder's
name serves.

| Part | From | Becomes |
| --- | --- | --- |
| Skill | `skills/*/SKILL.md`, `skills` paths, a root `SKILL.md` | skill and slash command `plugin:name` |
| Command | `commands/**/*.md`, or what `commands` names | the same; `db/migrate.md` is `plugin:db:migrate` |
| MCP server | `.mcp.json`, `mcp.json`, `mcpServers` | `plugin:<plugin>:<server>`, tools `mcp__plugin_<plugin>_<server>__<tool>` |
| Agent | `agents/`, `agents` paths | agent file `plugin:name` (PRD-066), which only narrows |
| Hook | `hooks/hooks.json`, `hooks` | hooks of the plugin (PRD-058), approved with it |

`${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_PLUGIN_DATA}` and `${CLAUDE_PROJECT_DIR}` are replaced in server
definitions and Markdown bodies and exported to stdio servers. A part that cannot work as written (a
server with `cwd` or `headersHelper`, an option without a default) is reported and not started: guessing
could run the wrong file.

### 2. Fetching runs nothing

- A folder is copied file by file through `os.Root`. A repository is fetched into a bare scratch
  repository, and files are written from `git ls-tree` and `git cat-file`. Nothing is checked out, so no
  hook, filter or attribute applies.
- Symlinks, submodules and unusable names (`..`, `.git`, `\`, `:`) are left out and listed.
- At most 5,000 files and 64 MiB per plugin, 512 MiB and two minutes per download.
- Addresses: `https`, `ssh`, `git@host:path`, `owner/repo`, local paths. Passwords in an address are
  refused. Hosts, users and refs cannot start with `-`, and `--end-of-options` precedes them. Git allows only
  the https and ssh transports (plus local files for a local path), ignores inherited `GIT_*`, and cannot prompt.
- A marketplace from the network cannot point at a local folder.

### 3. Approval

`onlybash plugin install` fetches to `staging/`, prints the review and asks. The review starts with every
server and hook command in full, `${VARIABLES}` unexpanded, control and invisible characters written out.
Without a terminal it prints the review and stops. **No flag accepts in advance**, so a `-p` run, a daemon
session or the agent's own shell, none of which has a terminal, cannot install.

`~/.onlybash/plugins/installed.json` (0600) records the source, commit, each file's SHA-256, a hash over
all of them, and where the person allowed the plugin: for themselves, or for named projects. At every load:

- the files are hashed again; one changed file withholds the whole plugin;
- parts are found only among the recorded files, so a file added later is not a new skill or server;
- an unreadable or unknown-version file approves nothing.

`plugin update` compares the new version with the approved one (commands added and removed, programs
changed, instructions changed) and asks again. Until then the old version stays.

### 4. On and off

`enabledPlugins` as in Claude Code. The nearest setting wins, with one difference:

| Setting | `false` | `true` |
| --- | --- | --- |
| Managed file | off | on, if installed |
| Project `settings.local.json`, then `settings.json` | off here | on only if a person allowed the plugin **for this project** |
| `~/.onlybash/settings.json` | off | on, if installed for the user |

A repository can ship both project files, so their `true` is a suggestion: `plugin list` and `/plugin`
show it with the command to accept it, and nothing is fetched. `extraKnownMarketplaces` is the same.
Projects are recorded by real path; a linked git worktree counts as its main checkout, so subagents have
the project's plugins. The repository must name the worktree back, or a folder could claim to be one.

### 5. Surfaces

- CLI: `plugin list|install|uninstall|enable|disable|update|validate`,
  `plugin marketplace list|add|update|remove`. `--plugin-dir` loads a folder for one conversation.
- TUI: `/plugin`. `y` works only after the whole review has been on screen, and long commands are wrapped,
  never cut.
- No API route. `/v1/skills` and `/v1/mcp` report plugin parts with `"scope": "plugin"`.

### 6. Hooks and agents

- **One approval.** The review shows each hook as the runner reads it: exact keys, with `if`, `timeout` and
  `onFailure`. The plugin's hash pins it. Every file is hashed again just before a hook runs, since a script may
  load others beside it.
- **A repository cannot switch off a guard.** For a plugin on at user scope, a project's `false` (or a project
  file that does not parse) drops everything but the hooks. The managed file, the user's file, and the person's
  own answer for the project stop them.
- **Whose `settings.local.json`?** The file does not say: a repository or an archive can ship it.
  `plugin disable --scope local` therefore also records the answer in `installed.json`, and the hooks stop only
  when both say so. A `false` written by hand does not stop them; `plugin list` says what does.
- `--plugin-dir` hooks never run. Agents from such a folder do, because they only narrow.
- Agent files go to `agentdefs` as roots with a fixed list of files, after the person's and the project's.
- The store is in OnlyBash's home, which the command sandbox (PRD-060) never makes writable.

### 7. Programs and monitors (card #445)

- `bin/` goes to the end of the `PATH` of the agent's commands (`ExecRequest.Path`). The check that lets a
  read-only command through knows these folders: a plugin's `rg` is not the system's. Added files count as a
  change of the plugin, as they would be found by name.
- A monitor is loaded, switched off and verified by the code for hooks (`hooks.Set.Monitors`), and kept by the
  registry of background commands, whose filter for the lines of `notify_on` it uses. An approval from before
  has `hook_version` below 17 and does not cover either; a plugin with hooks only is not asked about again.
- **No monitor outlives its daemon.** Its input is a pipe that the daemon holds. A helper in the monitor's own
  process group reads it and, at its end, kills the group; the monitor itself reads `/dev/null`. This works for
  a daemon that is killed, on every system with a POSIX shell. A program that leaves its process group on
  purpose (`setsid`) escapes, as it does from every command's end.
- The plugin's variables are set in the shell, not written into the command line: a folder called `$(x)` is no
  code.

## Alternatives

- **An `--accept <hash>` flag for CI.** The agent could use it too: one call prints the hash, the next
  accepts it. `--plugin-dir` covers CI.
- **Reading local marketplaces in place, as Claude Code does.** What runs would no longer be what was approved.
- **`git clone` with hooks off.** Filters and attributes from the user's configuration still run on checkout.
- **Approval in the project's settings, as for MCP servers.** A repository can ship that file.

## Compatibility

Without `installed.json` a run is unchanged: one missing file is looked for, and prompt, tools and requests
are the same. `enabledPlugins` and `extraKnownMarketplaces` leave the ignored list; odd values are skipped.

## Security

What remains: an approved server can do what the person can. Skills and commands are instructions to the
model from someone else, so the review lists their names, but a person has to open the files to read them.
Without a sandbox (PRD-060) the agent could write `installed.json` itself, though it could then already run
any command. A file that a server creates inside its own folder is not covered by the hash.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S69-1 | A Claude Code plugin with every part loads; Codex's two manifests and marketplace | `internal/plugins/plugins_test.go` |
| S69-2 | Fetching with hostile hooks, filters and submodules configured runs nothing | same |
| S69-3 | Symlinks, `..` and absolute paths are left out, from a folder and from git; limits | same |
| S69-4 | Refused addresses: option-like hosts, refs, users; `http`, `file`, `ext::`; credentials | same |
| S69-5 | The review holds the end of a 3,000-character command and no raw control characters | same |
| S69-6 | A changed file, an edited record and a corrupt store load nothing | same |
| S69-7 | An update lists changes, keeps the old version until approved, and refuses a swapped copy | same |
| S69-8 | Marketplace sources, pinning to its commit, reserved names, local paths from the network | same |
| S69-9 | Repository settings never enable, in either file, installed or not; scopes; worktrees, real and forged | `internal/config/plugins_test.go` |
| S69-10 | A run gets approved plugins only; `--plugin-dir` is ignored on a shared server | `internal/server/plugins_test.go` |
| S69-11 | No terminal, `n` and an empty answer install nothing; the full command cycle | `cmd/onlybash/cli_plugin_test.go` |
| S69-13 | Plugin hooks run from the installed copy; changed files, switches, two plugins with one command line | `internal/hooks/plugin_test.go` |
| S69-14 | A shipped `false`, in either file, or a broken file leaves guards on; the person's answer stops them | same |
| S69-15 | The review shows the command that runs, not a `Command` key beside it | `internal/plugins/plugins_test.go` |
| S69-16 | A run with plugin hooks and agents; sandboxed commands cannot write the store | `internal/server/plugin_hooks_test.go` |
| S69-12 | `/plugin`: `y` before the end does nothing; closing while fetching drops the result | `internal/tui/plugin_panel_test.go` |

## Implementation notes

Shipped as designed, in `internal/plugins` (format, fetching, store), `internal/config/plugins.go` (settings)
and `internal/skills/plugin.go`. The CLI inventory gained the `plugin` command, two settings keys and one
usage line.

Decisions made on the way:

- A plugin installed directly has the id `name@local`; a second one of that name from elsewhere is refused.
- `marketplace remove` refuses while its plugins are installed; Claude Code uninstalls them.
- Hooks and MCP servers in a marketplace entry are ignored, and reported, when the plugin has its own manifest.
- A hook that uses `${user_config.…}` is listed as unsupported.
- A changed plugin is listed under hooks even if it had none: its files can no longer be trusted to say so.

Not supported, and named in the review: the parts under Non-goals.

**Later:** plugin options (`userConfig` beyond defaults, `pluginConfigs`), `cwd` for MCP servers,
`--plugin-dir` for subagents, `forceRemoveDeletedPlugins` and `renames`, a start-up line for suggested
plugins, marketplaces in `/plugin`, `strictKnownMarketplaces` and `blockedMarketplaces` in the managed file.

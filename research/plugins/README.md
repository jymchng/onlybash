# Plugins in Claude Code and Codex — study for OnlyBash

Date: 2026-12-22. Written for [PRD-069](../../docs/prds/069-plugins.md).

Sources, read as Markdown on that date (`CC/` = `https://code.claude.com/docs/en/`):
`CC/plugins`, `CC/plugins-reference` (now the manifest reference), `CC/plugin-marketplaces`,
`CC/discover-plugins`, `CC/plugins/marketplace-reference`, `CC/plugins/components`,
`CC/plugins/loading`, `CC/plugins/security`, `CC/plugins/cli-reference`.
Codex: `https://developers.openai.com/codex/plugins/build.md`, and the source at `def35dcf1e`
(rust-v0.179.0); paths below are relative to `codex-rs/`.

## 1. Claude Code

**What a plugin is** (`CC/plugins-reference`). A folder, optionally with `.claude-plugin/plugin.json`,
where only `name` is required. Parts sit at the folder's root, not inside `.claude-plugin/`.

| Part | Default place | Manifest key | The key… |
| --- | --- | --- | --- |
| Skills | `skills/<name>/SKILL.md`, or one `SKILL.md` at the root | `skills` | adds |
| Commands | `commands/**/*.md`; a subfolder adds a segment (`db:migrate`) | `commands` (path, list, or map with `source`/`content`) | replaces |
| Agents | `agents/*.md` | `agents` | replaces |
| Hooks | `hooks/hooks.json`, wrapped in `"hooks"`; inline is unwrapped | `hooks` | merges |
| MCP servers | `.mcp.json` | `mcpServers` (path, map, list, `.mcpb` bundle) | merges, later wins |
| LSP servers, output styles, themes, monitors, workflows, `bin/` on `PATH`, channels | | | |

- Paths start with `./` and stay inside the plugin; `..` is an error. An unknown key is ignored.
- Names: `/plugin:skill`, `/plugin:command`, agent `plugin:agent`, server `plugin:<plugin>:<server>`
  (`CC/plugins/components`).
- Variables: `${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_PLUGIN_DATA}` (kept across updates),
  `${CLAUDE_PROJECT_DIR}`: replaced in MCP and hook definitions and in Markdown bodies, and exported to
  stdio servers and hooks. `${user_config.KEY}` comes from options the person is asked for.

**Marketplaces** (`CC/plugins/marketplace-reference`). `.claude-plugin/marketplace.json` with `name`,
`owner`, `plugins[]`. An entry's `source` is `./path` (from the marketplace's root), or an object:
`github`, `url` (git), `git-subdir`, `npm`, `archive`, `command`. Git sources take `ref` and a full
`sha`. An entry can carry manifest fields: they are the manifest when there is no `plugin.json`, add to
it with `strict: true` (default), and conflict with it under `strict: false`. Official names are reserved
for `github.com/anthropics/`.

**Install and enable** (`CC/plugins/loading`, `CC/plugins/cli-reference`). The id is `plugin@marketplace`.
`enabledPlugins: {"id": true}` in user, project or local settings; `extraKnownMarketplaces` lets a
repository name marketplaces. `~/.claude/plugins/` holds `installed_plugins.json`,
`known_marketplaces.json` and copies under `cache/<marketplace>/<plugin>/<version>/`. A plugin from a
local marketplace is read in place. `--plugin-dir` loads a folder for one session.

**Trust** (`CC/plugins/security`). "Plugins can run code on your computer." The details pane shows a
warning before installing; `plugin install` in a shell asks only when a marketplace entry runs an install
*command*. Marketplaces may update by themselves, and an update is not reviewed again.

## 2. Codex

- Same idea and mostly the same shapes. It reads `plugin.json` at the root (the portable
  agent-plugins.org format, with OpenAI's part under `extensions."com.openai"`), then
  `.codex-plugin/plugin.json`, then `.claude-plugin/plugin.json`
  (`utils/plugins/src/plugin_namespace.rs`).
- Portable MCP servers live in `mcp.json`, with `"type": "streamable-http"`.
- Marketplaces: `.agents/plugins/marketplace.json`, then `.claude-plugin/marketplace.json`
  (`core-plugins/src/marketplace.rs:23`). `source` may be `{"source":"local","path":"./x"}`.
- On and off is `[plugins."name@marketplace"] enabled` in `config.toml`; a project's file counts only in a
  trusted project.
- Git runs with repository variables removed from its environment (`core-plugins/src/git_policy.rs`) and
  `GIT_TERMINAL_PROMPT=0` (`core-plugins/src/loader.rs:1928`).

## 3. What was tried

With the finished implementation, both public catalogues were registered from GitHub:
`anthropics/claude-plugins-official` and `openai/plugins`. `commit-commands`, `github`, `hookify` and
`plugin-dev` were fetched and read without a problem; `github`'s `.mcp.json` has no `mcpServers` wrapper,
so both shapes are accepted. No code from any of them was run.

## 4. Decisions for OnlyBash

| Topic | Take | Differ |
| --- | --- | --- |
| Format, names, variables, ids, `enabledPlugins` | as Claude Code | |
| Codex manifests and marketplace | read | `apps` are not used |
| Before installing | | always shows every command and asks; nothing accepts in advance |
| A repository's `true` | | suggests only; the approval is kept outside the repository |
| Updates | | only when asked for, with a comparison and a new question |
| Local plugins | | copied and hashed like others; `--plugin-dir` is for development |
| Fetching | Codex's clean git environment | files are read from git's object store, never checked out |
| `npm`, `archive`, `command` sources, automatic updates | | left out: they need a package manager, more formats, or running a command |

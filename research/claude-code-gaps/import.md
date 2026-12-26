# Bringing over a setup from another agent (card #443, /import)

From public documentation only, read on 26 December 2026. The installed programs were
not used and not looked into.

* Claude Code (`code.claude.com/docs/en/`): `commands`, `cli-reference`, `memory`, the changelog.
* Codex (`developers.openai.com/codex/`): `config-basic`, `config-reference`, `mcp`,
  `custom-prompts`, `skills`, `subagents`, `guides/agents-md`.
* Gemini CLI (`github.com/google-gemini/gemini-cli`, `docs/`): `reference/configuration`,
  `tools/mcp-server`, `cli/custom-commands`, `cli/skills`, `cli/gemini-md`, `core/subagents`.
* Cursor (`cursor.com/docs`): `rules`, `skills`, `mcp`, `subagents`; the changelog of 1.6 for commands.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `/import [codex\|gemini\|cursor] [--dry-run] [--yes]`, `claude import` from the shell | the same, `onlybash import` |
| instruction files, MCP servers, commands, subagents, skills | the same, and Cursor's rules |
| a picker; `--yes` skips it | the same. What would replace something is not marked in it, `--yes` leaves it out, and it has a question of its own |
| `-p` lists what it found and names the command that confirms | the same |
| appends a copy of instruction files to the matching CLAUDE.md | to `AGENTS.md`; one that is not UTF-8 is left as it is |
| `/init` offers `/import` | missing |

## Where the files are

| | Codex | Gemini CLI | Cursor |
| --- | --- | --- | --- |
| own folder | `$CODEX_HOME`, else `~/.codex` | `.gemini` in `$GEMINI_CLI_HOME`, else in the home folder | `~/.cursor` |
| instructions | `AGENTS.md`, `AGENTS.override.md`; the same in a project | `GEMINI.md`, or the names in `context.fileName` | `.cursor/rules/**/*.mdc`, `AGENTS.md` |
| servers | `[mcp_servers.NAME]` in `config.toml` | `mcpServers` in `settings.json` | `mcpServers` in `mcp.json` |
| commands | `prompts/*.md`, the person's only | `commands/**/*.toml` | `commands/*.md` |
| agents | `agents/*.toml` | `agents/*.md` | `agents/*.md` |
| skills | `.agents/skills` | `.gemini/skills`, `.agents/skills` | `.cursor/skills`, `.agents/skills` |

Cursor keeps the person's own rules in the app, not in a file: those cannot be imported.
Only the files at the top of the project are read, not a `GEMINI.md` in a folder below.

## Decisions where the documentation is silent

* **Keys.** The pages do not say what happens to one in a server's `env`. Here no value of
  `env` or `headers` is copied, whatever its name: a plain setting such as `LEVEL=debug` has to
  be set again, but no key goes unseen. In arguments and addresses what looks like a key is
  taken out. A text with what looks like one is left out whole, with its file and line.
* **Trust.** A project's things go to the project's own files, so everything that holds for a
  repository's files holds for them. Gemini CLI's `trust: true` is not taken over.
* **Approval.** The person's own servers would start without a question here, so an imported
  one waits with `"disabled": true` for `/mcp enable`.
* **What was text stays text.** `` !`command` `` runs in a command of OnlyBash. In a prompt of
  Codex or Cursor it did not, so it is changed; Gemini's `!{command}` did run, and does.
* **Limits.** An agent's tools that are not known here are left out of its list. If none is
  left, the agent is not imported, because no list means every tool.

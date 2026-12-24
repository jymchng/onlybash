# Agent files

A Markdown file describes a subagent: when to use it, its instructions, and
what it may do. Claude Code's files load unchanged where the fields mean the
same.

```markdown
---
name: reviewer
description: Reviews a change for bugs. Use after a substantial edit.
tools: Bash, WebFetch
disallowedTools: Bash(git push *)
model: inherit
effort: high
permissionMode: plan
---
You review code. Report only defects you can explain…
```

The model sees each name and description in the `task` tool and decides when to
use one; you can also name it (`@` offers agent files in the TUI).

## Where files are read

`*.md`, up to 3 folders deep, in this order. The first file of a name wins, so a
repository cannot replace your own agent. (Claude Code puts the project first.)

1. `~/.onlybash/agents/`
2. `~/.claude/agents/`
3. `<project>/.onlybash/agents/`
4. `<project>/.claude/agents/`
5. `agents/` of each [plugin](plugins.md) that is on, named `plugin:name`

At most 200 files of 64 KiB per folder; links may not lead out of the folder
(for a project: out of the project). A bad file is skipped, and starting an
agent of its name fails with the reason. `onlybash doctor` and
`GET /v1/agent-definitions` list bad files. The list the model sees is fixed
for a run; the file itself is read when the agent starts.

Agent files are not read with `--bare`, by a shared server, or with
`"agentDefinitions": false` in your settings. `--setting-sources` limits them to
your folders (`user`) or the project's (`project`).

## From the command line

`--agents` defines agents for one conversation; nothing is saved.

```bash
onlybash --agents '{"reviewer": {"description": "Reviews a change", "prompt": "Look for bugs.", "tools": ["Read", "Grep"]}}'
onlybash -p --agents ./agents.json "Review my changes"
```

Each key is a name; `prompt` is what is the body in a file, and may be empty. The other
fields are those below; `tools` and `disallowedTools` are a list or text. They only
narrow, like an agent file. They go before files of the same name, and count with
`--bare`, `--setting-sources` and `"agentDefinitions": false` too. A path works only
with `-p`. OnlyBash does not start with a definition it cannot read, and names each
problem; it warns about a field without effect. `color` is ignored.

## Fields

| Field | Effect |
| --- | --- |
| `name` | required: letters, digits, `-`, `_`; at most 64 |
| `description` | required; shown to the model, at most 300 characters |
| `tools` | the only tools it gets, of those its parent has. `mcp__server`, `mcp__server__tool` and a trailing `*` work. Leave it out for all of the parent's. |
| `disallowedTools` | tools or rules such as `Bash(git push *)` to refuse, or a glob for tool names (`Web*`, `mcp__*`); `BashUnsandboxed` for commands outside the sandbox only |
| `permissionMode` | a limit, never a grant: the stricter of this and the parent's mode |
| `model` | see below |
| `effort` | `low`, `medium`, `high`, `xhigh`, `max`; without it the provider's default, not the level saved with `/effort` |
| `isolation` | `worktree` or `none`, when the call does not say |
| `background`, `color` | accepted, no effect |
| any other | accepted with a warning |

The body is placed before the normal system prompt (at most 32 KiB). A `tools`,
`disallowedTools` or `permissionMode` that cannot be read makes the file
invalid. A name in `disallowedTools` that no tool has refuses nothing; OnlyBash
[says so](configuration.md#permissions) with the likely right spelling.

**Only narrower.** An agent file cannot add a tool, widen a mode, start an MCP
server or run a hook. Its limits also bind the agent's own subagents, and such an
agent is not offered `spawn_session`, which starts sessions with their own
permissions.

**Commands outside the sandbox.** With the [command
sandbox](configuration.md#leaving-the-sandbox) on, `disallowedTools:
BashUnsandboxed` keeps every command of the agent inside it, and
`BashUnsandboxed(git push *)` only those that match; both still run inside.
`Bash(git push *)` refuses the command inside and outside. This holds in every
mode, bypass included, and over your own `BashUnsandboxed` allow rules. With the
sandbox off nothing is outside it, so `BashUnsandboxed` refuses nothing. Patterns
match the command's text, as `Bash(…)` patterns do; `BashUnsandboxed` without a
pattern has no such gaps.

**Read-only agents.** OnlyBash reads files with `bash`. An agent whose tools
include `Read`, `Grep`, `Glob` or `LS` but not `Bash`, `Edit` or `Write` gets
`bash` limited to read-only commands; `Read` also gives it `view_image`. One with `Edit` or `Write` but no `Bash`
cannot start: add `Bash`. `disallowedTools: Edit, Write` alone does not stop
`bash` from changing files; use `permissionMode: plan`.

## Model

The file's `model`, else `ONLYBASH_SUBAGENT_MODEL`, else the parent's model.

- `inherit` or nothing: the next in that order.
- A name in your `agentModels` setting, for example
  `"agentModels": {"haiku": "openrouter/some-small-model"}`: its value.
- `provider/model`: in your own files, any configured provider; in a project's
  files, only the parent's provider.
- Anything else, or a model `availableModels` leaves out: the next in that
  order, with a warning.

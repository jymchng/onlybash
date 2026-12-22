# PRD-066: Agent definition files

Status: implemented · Wave: 3 · Depends on: 058 (`settings_dir`) · Enables: —

Research: [Claude Code](../../research/claude-code-features/README.md), section 3.4; the other
five studies do not cover it.

## Problem

1. **Subagents cannot be described in files.** `task` takes an agent's id or name, or a new name
   (`internal/runtime/tools_task.go:160`). A new name becomes a clone of the parent with the same
   capabilities and sandbox and no prompt of its own (`internal/server/delegator.go:257-271`). A
   team cannot commit "our reviewer", and an agent created through the API lives in one machine's
   store.
2. **A child does not get its parent's restrictions.** The child's metadata is built from scratch
   (`delegator.go:64-98`). The parent's `tools`, `disallowed_tools`, `setting_sources`, `bare`,
   `disable_skills`, MCP choice and mode ceiling are not copied, although `tools` and
   `disallowed_tools` are enforced per task (`internal/runtime/tools.go:319`,
   `internal/server/executor.go:1012`). So a run with `--disallowedTools` can delegate to a child
   that has those tools. This contradicts "Delegation only narrows" (`docs/ARCHITECTURE.md:83`).
3. **Improvised names stick.** A clone is stored under its name, and the next `task` call with that
   name reuses it when it is the only match (`delegator.go:230-233`), even from another parent with
   a different sandbox and model.

Items 2 and 3 were found by reading and need failing tests first.

## Goal

A Markdown file defines a subagent: when to use it, its instructions, tools, model, effort and
permission mode. Claude Code's files load unchanged where the fields mean the same. A definition,
wherever it comes from, can only narrow its parent.

## Non-goals

- Telling the model when to delegate. It sees names and descriptions and decides.
- `maxTurns` or any run limit: subagents keep unlimited runs (`delegator.go:280-285`).
- Giving a child its parent's transcript.
- `hooks`, `mcpServers` and `memory` in frontmatter; running the main session as an agent.

## Design

### 1. Files

```markdown
---
name: reviewer
description: Reviews a change for bugs. Use after a substantial edit.
tools: Bash, Read
disallowedTools: WebFetch
model: inherit
effort: high
permissionMode: plan
---
You review code. Report only defects you can explain…
```

| Order | Folder |
| --- | --- |
| 1 | `~/.onlybash/agents/` |
| 2 | `~/.claude/agents/` |
| 3 | `<project>/.onlybash/agents/` |
| 4 | `<project>/.claude/agents/` |

- The first definition of a name wins. This is the order skills use
  (`internal/skills/skills.go:84-107`), and it means a repository cannot replace a person's own
  agent. Claude Code puts the project first; document the difference.
- `<project>` is the run's `settings_dir` (PRD-058), so a child in a worktree sees the same
  definitions as its parent.
- `*.md`, up to 3 folders deep, at most 200 files of 64 KiB per root. Opened through `os.OpenRoot`,
  so a symlink cannot lead outside the folder.
- `name` (letters, digits, `-`, `_`; at most 64) and `description` are required. A bad file is
  skipped and reported; the others still load.
- The frontmatter reader is `split` from `internal/skills/skills.go:289`, moved to
  `internal/frontmatter`. It tolerates unquoted colons in descriptions, which strict YAML rejects,
  and gains inline lists (`[a, b]`).
- Files are read at the start of each run, so an edit applies from the next turn.

### 2. Fields

| Field | Effect |
| --- | --- |
| `description` | shown to the model |
| body | the agent's `SystemPrompt`, placed before the normal prompt (`loop.go`, `baseSystemPrompt`); 32 KiB cap |
| `tools`, `disallowedTools` | section 3 |
| `permissionMode` | a ceiling, never a grant; section 3 |
| `model` | section 4 |
| `effort` | `low` to `max`; otherwise ignored with a warning |
| `isolation` | `worktree` or `none`, used when the call does not say |
| `background`, `color` | accepted, no effect: every subagent runs in the background |
| any other | accepted with a warning naming the field |

A field that would have *restricted* the agent is never dropped quietly: an unreadable `tools`,
`disallowedTools` or `permissionMode` makes the definition invalid.

### 3. Only narrower than the parent

**Inherited restrictions (fixes problem 2).** Every child, defined or improvised, gets the parent's
`tools`, `disallowed_tools`, `setting_sources`, `bare`, `disable_skills`, `mcp_config`,
`strict_mcp_config` and mode ceiling. Turns started by a message carry them too
(`internal/server/messenger.go:344`).

**Tools.** `tools` goes into new metadata, `agent_tools`: one line per ancestor that has a
definition. A tool is offered only if every line allows it, after the existing `tools` filter.
Unlike that filter, which always keeps MCP tools (`internal/runtime/tools.go:338`), this one covers
`mcp__` names, with `mcp__server` and a trailing `*`. The tools that end a run always stay.
`disallowedTools` is appended to `disallowed_tools`, so `Bash(git push *)` works there. A specifier
inside `tools` is not supported and makes the definition invalid.

**Read-only agents.** OnlyBash normally offers the model no file tools; reading happens in `bash`. A
Claude Code file with `tools: Read, Grep, Glob` would leave an agent with nothing. So when a list
names `Read`, `Grep`, `Glob` or `LS` and none of `Bash`, `Edit` or `Write`, the child gets `bash`
with a `plan` ceiling, which allows only read-only commands. A list with `Edit` or `Write` but no
`Bash` cannot be honoured without file tools: starting that agent fails with a message saying to add
`Bash`.

Unknown names are reported. If no name in the list exists, starting the agent fails.

**Mode.** The child's ceiling is `core.NarrowPermissionMode` of the parent's current mode, the
parent's ceiling and `permissionMode`, stored in the existing ceiling metadata
(`internal/server/workflow.go:16`). `default` means `manual`. `bypassPermissions` in a file
therefore grants nothing.

**Sandbox, capabilities, approval policy, depth limit** come from the parent, as today.

### 4. Model

Order: the definition, `ONLYBASH_SUBAGENT_MODEL`, the parent's model.

- `inherit` or nothing: the next in order.
- A key of the new user setting `agentModels`, for example `{"haiku":
  "openrouter/some-small-model"}`: its value. Read from the user, managed and environment layers
  only.
- `provider/model`: used in a **user** file if that provider is configured; in a **project** file
  only if it is the parent's provider. A repository must not choose where code is sent.
- Anything else, such as `sonnet` with no mapping: the next in order, with a warning. The binary
  contains no model names.
- `availableModels` applies as elsewhere.

### 5. Choosing an agent

`resolveChild` (`delegator.go:226`) looks for:

1. an agent id;
2. an API agent a person created (no `auto` label) with that unique name, as today;
3. a definition;
4. an improvised agent with that name **created by the same parent agent** (fixes problem 3);
5. a new improvised agent, as today.

A definition creates a new agent record per call, labelled `definition` and `definition_source`, and
removed with its session like other automatic agents. The record is a copy, so editing the file does
not change a running child.

### 6. What the model and the person see

- The `task` description gains a sorted list, `name: description`, only when definitions exist.
  Descriptions are cut at 300 characters and the list at 8 KiB, with a note of how many were left
  out. The list is fixed for a run, so the prompt cache holds.
- A project description is untrusted text, as `AGENTS.md` is. It appears as plain list items.
- `@` in the TUI offers definitions beside agents (`internal/tui/mention.go:45`).
- `GET /v1/agent-definitions?project_dir=` returns definitions and problems. `onlybash doctor`
  prints the problems. `subagent.started` carries `definition`, the model used and any warnings.
- `agentDefinitions: false` in user or managed settings turns the feature off.

Definitions load only where `LocalProjects` is on, and not with `--bare`.

## Alternatives

- **Sync files into API agents.** Two sources of truth, and stale records.
- **Extend `tools` instead of adding `agent_tools`.** `--tools` keeps MCP tools by design; changing
  that would break people who use it.
- **Offer file tools to agents that list `Read`.** Closer to Claude Code, but it brings back tools
  OnlyBash leaves out on purpose.
- **Map Claude's model aliases in the binary.** Not allowed, and wrong for other providers.

## Compatibility

- With no definition files, prompts and tool schemas are unchanged.
- **Existing `.claude/agents` files take effect after the upgrade**: they are listed to the model
  and used when it names them. They run no code and grant nothing, and `.claude/skills` already
  works this way. The release notes say so and name the switch.
- Children now obey `--tools`, `--disallowedTools`, `--bare` and `--setting-sources`. A script that
  relied on a child escaping them changes behaviour; this is a defect fix.

## Security

- A project file can add text to a child's prompt and suggest a model on the parent's provider. It
  cannot add tools, widen a mode, choose another provider, start an MCP server or run a hook.
- `plan` mode judges commands by their text. PRD-060's sandbox is the firmer limit.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S66-1 | Frontmatter: lists in three forms, colons in descriptions, missing name, unknown fields; skills parse as before | `internal/frontmatter/frontmatter_test.go` |
| S66-2 | Discovery: order, depth and size limits, symlink out of the folder, one bad file | `internal/agentdefs/agentdefs_test.go` |
| S66-3 | The child's request has the body, model, effort and only the allowed tools | `internal/server/agentdefs_test.go` |
| S66-4 | A parent with `disallowed_tools`, `tools` or a plan ceiling: a defined child, an improvised child, a grandchild and a message-started turn all keep it | `internal/server/delegator_test.go` |
| S66-5 | `permissionMode: bypassPermissions` under a manual parent stays manual | same |
| S66-6 | `tools: Read, Grep` runs `ls` and refuses `touch`; `Edit` alone fails to start with the reason | same |
| S66-7 | MCP tools are filtered by `agent_tools`; `finish` stays | `internal/runtime/tools_test.go` |
| S66-8 | Model: mapping, unmapped alias, project file naming another provider, environment variable | `internal/server/agentdefs_test.go` |
| S66-9 | Two parents using the same improvised name get separate agents; an edited file is used by the next call | `internal/server/delegator_test.go` |
| S66-10 | No definitions: the `task` schema equals the inventory golden | `internal/runtime/inventory_test.go` |

## Acceptance

- A Claude Code agent file with `tools: Read, Grep, Glob` and `model: sonnet` works as a read-only
  subagent on the parent's model, with one warning about the model.
- No definition gives a child a tool, mode, sandbox permission or provider its parent lacks.
- `go test -race ./internal/agentdefs ./internal/runtime ./internal/server` passes.

## Rollout

1. Inherited restrictions and improvised-name reuse (S66-4, S66-9): a fix that can ship first.
2. `internal/frontmatter` and `internal/agentdefs`; `agent_tools`; `resolveChild`.
3. The `task` list, the API route, `@`, `doctor`; `docs/agents.md`, `docs/configuration.md`.

**Later:** `skills` to preload, `omitClaudeMd`, `--agents` JSON, `--agent` with a definition,
per-agent memory.

## Implementation notes

Shipped: `internal/agentdefs` (reading, `List`), `internal/server/agentdefs.go` (narrowing, model),
`internal/runtime/agent_tools.go` (the `agent_tools` filter), the API route, `@`, `doctor`,
`docs/agents.md`. Inherited `--tools`, `--disallowedTools`, `--bare` and ceilings were already in
`internal/server/restrictions.go`; `agent_tools` joined that list.

Differences from the design:

- An invalid file keeps its name: starting that agent fails with the reason, and a later folder's
  file of the same name is not used. Otherwise the name would become an improvised agent with all
  of the parent's tools, or a repository could take over a name whose user file has a mistake.
- Misspelled, indented, repeated or partly unreadable `tools`, `disallowedTools` and
  `permissionMode` make the file invalid. A rule in parentheses for a tool that has none (such as
  `Task(x)`) does too.
- `core.NarrowPermissionMode` ranks `dontAsk` above `auto`, so a file's `auto` would have widened a
  `dontAsk` parent. Definitions use their own order, with `dontAsk` just above `plan`. Under
  approval policy `always`, `acceptEdits` counts as `manual`, because it would skip approvals.
- An agent from a file, and its subagents, are not offered `spawn_session`: a spawned session has
  its own permissions.
- The file is read when the agent starts, not once per run; the list the model sees is fixed.
- `--setting-sources` applies to agent files.
- An improvised agent is reused by the same parent only while the parent's model, sandbox and
  policy are unchanged.
- MCP tools are filtered from `Config.ExternalTools` itself, so PRD-068's on-demand tools are
  covered; the filter keeps a tool named `mcp`.
- `extensions.agentDefs` takes extra folders with a name prefix, for PRD-069. They are not trusted
  to choose a provider.

Cut: the TUI does not show a definition's warnings (they are in `subagent.started`, the daemon's
log and `doctor`). A turn a person types in a finished agent's session runs with that turn's
settings, not the file's limits, as for the other inherited restrictions.

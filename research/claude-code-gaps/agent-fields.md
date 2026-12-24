# The fields of agent files

Read on 2026-12-24 in the public documentation: `sub-agents` ("Supported frontmatter fields",
"Preload skills into subagents", "Enable persistent memory", "What loads at startup"). The
installed program was not used. For card #409.

- `maxTurns`: "When the subagent reaches the limit, Claude Code returns its output marked as
  partial, and Claude can resume it to continue."
- `skills`: "The full skill content is injected", "up to the first 32 distinct names"; not one with
  `disable-model-invocation: true`; one that is missing or disabled is skipped.
- `omitClaudeMd`: "without the user, project, and local CLAUDE.md files"; "managed policy files still
  load"; a subdirectory's file still loads when the agent works there.
- `memory`: `~/.claude/agent-memory/<name>/`, `.claude/agent-memory/<name>/`,
  `.claude/agent-memory-local/<name>/`; "the first 200 lines or 25KB of `MEMORY.md`"; part of auto
  memory, so off with it.
- `mcpServers`: a name of a configured server, or a definition, which in a project's file needs
  the trust of the folder.
- `color`: eight names, "in the task list and transcript".

## What OnlyBash does otherwise, and why

- A server written out is never started: a project's file would start a command.
- `memory` gives no Read, Write and Edit: the notes have a tool of their own, `auto_memory`, with its
  limit of 8 KB.
- `memory: user` in a repository's file needs the trust of the repository: its text would otherwise
  read and change notes that the person's own agent of that name uses.
- A `maxTurns` that cannot be read makes the file invalid, like the other limits.
- OnlyBash has no managed instruction files, so `omitClaudeMd` leaves out all of them.

The documentation does not say whether `tools` must name the servers of `mcpServers`. Here it need
not: the field would otherwise do nothing for an agent with `tools`.

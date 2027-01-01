# The frontmatter and variables of skills

Read on 2026-12-24: `https://code.claude.com/docs/en/skills.md` ("Frontmatter reference",
"Available string substitutions", "How injected commands run", "Skill paths don't match").
The installed program was not used. For card #403.

## What the documentation says

- "Claude Code ignores a field it doesn't recognize without reporting an error."
- `when_to_use`: "Appended to `description` in the skill listing and counts toward the
  1,536-character cap."
- `arguments`: "a space-separated string or a YAML list. Names map to argument positions in
  order." A named placeholder "with no matching argument expands to an empty string"; an
  indexed one "stays in the content unchanged". An empty named one counts as having taken
  an argument, so nothing is appended as `ARGUMENTS:`.
- `model`: "Model for the turn when you run this skill with `/name`. Accepts `/model` values,
  or `inherit` […] When Claude runs the skill, the session keeps its model."
- `effort`: "Effort level for the rest of the current turn. Overrides the session effort
  level, but not the `CLAUDE_CODE_EFFORT_LEVEL` environment variable."
- `paths`: "Glob patterns for the files that activate this skill, as a comma-separated string
  or a YAML list."
- `metadata`, `license`, `compatibility`: accepted, not acted on.
- `${CLAUDE_SKILL_DIR}` and `${CLAUDE_PROJECT_DIR}` count in the content and in "Bash rules in
  the `allowed-tools` frontmatter".
- "Claude Code still replaces `${CLAUDE_*}` variables […] after it inserts the arguments."
- Indexed arguments "use shell-style quoting": `"hello world"` is one.
- Boolean fields also take `yes`, `no`, `on`, `off`, `1` and `0`.

Nothing is said about a path with blanks in an injected command.

## What OnlyBash does otherwise, and why

- `paths` stands in the listing and is not matched. There are no Read, Edit or Write tools
  that would say which file is worked on, and a tool list that changes in a conversation
  costs the provider's cache. Rules with `paths` are treated the same way.
- A field without effect is named in `/skills`.
- A variable inside an argument stays text: an argument is data.

## What `allowed-tools` allows (read again 2026-12-28, for card #468)

- "When you or Claude invoke a skill, its `allowed-tools` field lets Claude use the listed tools
  without prompting you for approval." It is for the agent's own calls, not only for the injected
  commands, which is all OnlyBash did.
- "The grant clears when you send a message after the turn that invokes the skill ends." Here it
  ends with the turn.
- "The classifier can block a Bash or PowerShell command listed in `allowed-tools`": auto mode.
- "Claude Code applies a project skill's `allowed-tools` even in a `-p` run in a folder you've
  never trusted." Not here: a repository's files only restrict before it is trusted.
- "When the closest repository at or above the working directory looks bare, Claude Code ignores
  `allowed-tools` for a Bash command that contains `git` or that Claude Code can't parse."
- "Claude Code ignores `allowed-tools` in a skill from an MCP server", and with
  `allowManagedPermissionRulesOnly`.
- "An alias: `Skill(review)`: the bundled `/code-review`, through its `/review` alias."

## Folders that give no skill (2.1.355 on Linux, seen on 2027-01-01, card #541)

`/skills` in a throwaway configuration whose `skills` folder had: a good skill, a folder with
`skill.md`, one with `Skill.md`, one with only `README.md`, an empty `SKILL.md`, a header that does
not end, a link to nothing, two links in a circle, `synced/x/inner`, `group/child/SKILL.md` and a loose
`loose.md`.

- It listed three: the good one, the empty one and the one whose header does not end.
- All others were missing, and the panel gave no reason. So `skill.md` does not count where the
  disk tells capitals apart.
- OnlyBash leaves out the same folders and also the empty file and the open header, and says why.

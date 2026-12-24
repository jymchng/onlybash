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
- `effort` counts when a person types the name, not when the model loads the skill.

## Seen and left open

- Shell-style quoting of indexed arguments.
- The other spellings of booleans. `disable-model-invocation: yes` is read as no.
- A comment behind a value (`user-invocable: false # …`) is read as part of the value.

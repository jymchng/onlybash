# Scan of a subagent's report

Read on 2026-12-28 from the public page `sub-agents`, "Subagent output scanning" (card #456).

- A backslash goes into text that imitates the program's own output: a `<system-reminder>` tag, a line that starts with `Human:` or
  `Assistant:`.
- A line `[harness: subagent output matched instruction-shaped pattern(s): …` goes before a report with such a tag or a mention of permission
  settings (`bypassPermissions`, `--dangerously-skip-permissions`). The mention itself stays as written.
- Nothing is removed, reworded or judged, and no permission changes.

Here the line has words of its own. `User:` and `System:` at the start of a line, `<task-notification>` and the marks of a typed command are broken up too.

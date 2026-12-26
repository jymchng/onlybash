# Auditing instructions (card #443, /doctor prompt-audit)

From Claude Code's public documentation only (`code.claude.com/docs/en/`), read on 26 December
2026: `memory` ("Audit your instruction files"), `skills` ("Check your setup with /doctor"),
`commands`, the changelog. The installed program was not used and not looked into.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `/doctor prompt-audit [path]`, one file or folder with a path | the same |
| CLAUDE.md, CLAUDE.local.md, AGENTS.md, rules, skills, commands, subagents, output styles in `.claude/` and `~/.claude/` | the same, `.onlybash/` and OnlyBash's home, `~/.codex/AGENTS.md`, which OnlyBash loads too |
| saved memories are checked | the project's notes; a change goes through `auto_memory` |
| stale paths and commands and contradictions come first | the same order |
| instructions written for older models, broad ask-first rules, always-delegate, "treat earlier answers as done", styles such as "sacrifice grammar"; stop-early guidance stays | the same |
| a report with proposed edits; nothing changes until you ask | the same, and it asks which to make. Until the turn ends every write needs a yes, in every mode |
| runs through the skill `/claude-api`, so that skill's switch turns it off | part of `/doctor`; `skillOverrides` for `doctor` turns it off |
| alias `/checkup` | missing |

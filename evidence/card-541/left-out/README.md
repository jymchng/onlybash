# A skill folder that gives no skill is named (card #541)

`before` is the released v0.8.220, `after` this branch. Both ran in tmux with a stand-in model and a
throwaway home whose `~/.claude/skills` has: `gone`, a link to nothing; `loop`, a link to itself; `lower`
with `skill.md`; `nofile` with only a `README.md`; `open`, whose header does not end; `notes-only`, a header
without instructions; `release-notes`, a good one; and two that are no skills by design, `synced/1_2/pdf` and
`group/one`. The project has `apps/web/.claude/skills/deploy`.

| File | What was typed |
| --- | --- |
| `01-skills-panel` | `/skills`, 100 columns, 30 lines |
| `02-skills-panel-60-columns` | the same window made 60 columns wide: what has no room is counted |
| `03-onlybash-skills-and-config-check` | `onlybash skills`, `onlybash config check` |
| `04-onlybash-doctor` | `onlybash doctor`, its last lines |
| `after-05-repository-not-trusted` | `onlybash skills` and `config check` before the repository is trusted |

Claude Code 2.1.355 in the same case: [its /skills](../../../research/claude-code-agent-ux/screenshots/cc-541-skills-left-out.txt)
leaves the folders out and gives no reason.

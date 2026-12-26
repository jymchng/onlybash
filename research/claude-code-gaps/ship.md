# `/ship` and `/steward` in Claude Code (card #437)

Sources: <https://code.claude.com/docs/en/ship-command> and
<https://code.claude.com/docs/en/ship-command-troubleshooting>, read on 25 December 2026.
Nothing else was looked at.

| Claude Code | OnlyBash |
| --- | --- |
| `/ship [level] [pr] [+bot] \| stop \| terms`, `/steward [pr] [+bot] \| stop \| terms`; level `high` by default | the same |
| only a line that the person types; not `claude -p`, another session or a program | the same; also refused when a command of the agent sends the line to the daemon |
| Claude Code commits, pushes and opens the pull request itself, outside the sandbox and without its ask rules; a line says so for a few seconds first | the model does it with `bash`, so the rules, the mode and the sandbox hold as always |
| leaves the commit to the person for names of secrets, a public repository, files that configure git, CI or an agent, and another person's pull request | the same, without the files that configure something; the public repository is told to the model, not enforced |
| the watch is a scheduled task `/steward --tend …`, listed in `/tasks` | the same: a wake of the tool `reminder` |
| ends at merged or closed, after seven days, on Esc, another branch, `/loop`, plan mode, no next check-in | the same |
| ends when git's settings or a file that the watch relies on changed, or on a label of PR Steward | no |
| no watch in bypassPermissions mode, in the background, with a deny rule on `git push` | the same |
| in check-ins `gh` and `git` are cut to a short list; merging, approving, auto-merge and force-push are blocked; no connectors, WebFetch, WebSearch | the same from the first turn on, also in `/ship`'s own: a short list for `gh` and one form of `git push`; other `git` commands run except those that change what a push does |
| git hooks do not run for the watch's commits and pushes | they run |
| comments of the person, of people with write access, and of `+bot` | the same, told to the model |
| `.claude/skills/steward/SKILL.md` | the same, in a trusted repository |
| GitLab, Bitbucket, Azure DevOps, self-hosted servers | no, GitHub first |
| `skillOverrides` `ship-local`, `steward`; `CLAUDE_CODE_DISABLE_SHIP=1` | the same, and `ONLYBASH_DISABLE_SHIP=1` |

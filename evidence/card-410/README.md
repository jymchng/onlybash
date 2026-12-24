# Card #410: hooks in the header of skills and agent files

The branch's program with the stand-in model, at 100 and 60 columns. `~/.claude/skills/guard/SKILL.md` has a
`PreToolUse` hook that writes `checked` to a file and a `Stop` hook with `once` that writes `done`; the project's
`.claude/agents/reviewer.md` has a `Stop` hook. Nothing is approved at the start.

| File | What it shows |
| --- | --- |
| 01 | the start names the hooks that wait |
| 02 | `/guard` works, and says that its hooks do not run and what to do |
| 03 | `/hooks` lists both files |
| 04 | the skill's hooks in full, before the decision |
| 05 | approved |
| 06 | the skill is still in use: the next commands are checked, and `done` came with the end of the first turn |

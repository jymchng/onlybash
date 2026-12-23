# Card #283: commands in .claude/commands, skills of the whole repository

The real binary in tmux, 30 rows, with a temporary home and a stand-in model
that answers with the text it got. "before" is dev at 8fe812b, the rest is this
branch. `.txt` is the screen as text, `.ansi` the same with colours (`cat` it).

The project is a git repository, started in `pkg/a`:

    pkg/a/.claude/commands/fixit.md               no header
    .claude/commands/frontend/component.md        with a header
    .claude/commands/broken.md                    the header does not end
    .claude/skills/rootskill/SKILL.md             no header
    ~/.claude/commands/standup.md                 the person's own

Typed: `/fix`, `/fixit 42 now`, `/frontend:component Button`, `/skills`, twice
down, esc; then `.claude/commands/usage.md` was written, `/reload-skills`,
`/usage`; at the end the window was resized.

| File | Shows |
| --- | --- |
| 01, 03 | before: `/fixit 42 now` reaches the model as it was typed (100 and 60 columns) |
| 02 | before: no skill found from `pkg/a`, not even the one of the top folder |
| 04, 09 | `/fix` offers `/fixit` |
| 05, 10 | both commands reach the model as their text, with the arguments filled in |
| 06, 11 | `/skills`: all four, the file of the selected one, the broken file named |
| 07, 12 | `/reload-skills` finds `usage`, which takes the place of the built-in `/usage` in the menu |
| 08, 13 | `/usage` runs it |
| 14 | the window made wider, 60 to 100 columns |
| 15 | `onlybash skills`, `onlybash skills path`, and `onlybash -p "/fixit 7"` |

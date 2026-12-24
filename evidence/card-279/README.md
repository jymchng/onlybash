# Card #279: instruction files are loaded whole

Real binary in tmux at 100 and 60 columns, temporary home, local stand-in model that
answers with the size of the system prompt it got and whether it saw the last line of
`CLAUDE.md`, a rule of `~/.claude/rules` and a rule of the project. "Before" is dev at
d1f38b8f, "after" is this branch. `.txt` is plain, `.ansi` has the colours.

| File | Typed | Shows |
| --- | --- | --- |
| `01-before-39-kb-file` | `hello` | 25,825 bytes; last line and both rules missing, nothing said |
| `02-after-39-kb-file` | `hello` | 48,591 bytes; all three there |
| `03-after-260-kb-file` | `hello` | the file is cut and a linked rules folder left out, both said; the short rules are still loaded |
| `04-status` | `again`, `/status` | the same in the "Instructions" rows, and no second warning in the conversation |
| `05-memory` | `/memory` | the same under each file |
| `06-print-mode.txt` | `onlybash -p hello` | the warning (stderr), then the answer |

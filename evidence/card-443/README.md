# Card #443: /import, /doctor prompt-audit

The built program in tmux, at 100 (`100-*`) and 60 columns (`60-*`), with a made-up home, a
made-up key and a stand-in model. `.txt` is the screen as read, `.ansi` with its colours.

`*-a`, in the terminal app:

1. the command in the menu
2. the list: what replaces nothing is marked; a prompt with what looks like a key is left out
3. a command of which another one is there, not marked
4. marked by hand: the question before it is replaced
5. after No: the others are imported, with what to do for each server
6. `/mcp enable docs`: only now OnlyBash tries to start it (there is no such program here)

`*-b`, in a shell:

1. `onlybash import --dry-run`
2. `onlybash import codex`, answered with `all`: the command that is there stays
3. a search for the key in all that was written finds nothing; the settings have `${NAME}`
4. `onlybash -p '/import cursor'` only lists

## /doctor prompt-audit

`audit-100`, `audit-60`: a stand-in model with a script plays the agent, so its findings are made up; the
question, the permission and the list of files are OnlyBash's.

1. the command in the menu
2. the report, and the question which edits to make
3. after "All": the write still needs a yes
4. after No: the file is as it was
5. a folder without Markdown files

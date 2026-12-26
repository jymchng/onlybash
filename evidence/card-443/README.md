# Card #443: /import, /doctor prompt-audit, /batch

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

## /batch, and /doctor prompt-audit once more, with a real model

`batch-100`: the built program, model gpt-6-luna, asked as a person would, on a made-up project of six modules
with a local bare origin. `gh` is a script that writes down what it is asked and gives a made-up address. At most
three subagents at once (`ONLYBASH_MAX_CONCURRENT_SUBAGENTS=3`). 01, 05, 06 and 07 are from builds before the last
changes to the texts; 02, 03, 04, 08 and 09 are from the last one.

1. a file that a part needs is not committed: it says so and does not ask to start
2. the plan and the question
3. three agents at work, the others wait
4. all six done, each pushed and with a pull request; merged together, the tests pass
5. another run: one part failed, and stays in the table with the reason. (Part 4 had not pushed; the first
   `gh` script did not notice. The text now says to push first, and the script checks it.)
6. before the stop
7. after `Ctrl+X Ctrl+K`: the waiting parts do not start. (The worktree in row 3 is the model's mistake: that agent
   had changed nothing. It is now told so.)
8. `/doctor prompt-audit` on a project with four planted faults: three found, none wrongly reported; the repeated
   line was found in three earlier runs and missed in this one
9. after "All" and a yes to the write

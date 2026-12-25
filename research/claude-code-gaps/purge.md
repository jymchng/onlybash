# Deleting what is kept about one project (card P24)

From Claude Code's public documentation (`claude-directory`, "Clear local data";
`cli-reference`) and its changelog, read on 25 December 2026. The installed
program was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `claude purge [path]`; before 2.1.288 `claude project purge` | `onlybash purge PATH` |
| `--dry-run`, `-y`/`--yes`, `-i`/`--interactive` | the same |
| `--all` for every project; without a path a list to pick from | left out: the card is about one named project. No path is an error, and so is `/` |
| prints the plan, then `Delete 3 item(s) for … from this computer? This can't be undone. [y/N]` | the same order, only `y` deletes |
| transcripts and auto memory | conversations with events, workspace and artifacts; auto memory |
| `tasks/`, `debug/`, `file-history/` of each session | task lists and file snapshots. OnlyBash's debug logs are not kept by session: they stay |
| the project's lines in `history.jsonl` | the same file name, the same rule |
| the project's entry in `~/.claude.json`: trust, history, MCP servers | trust and hook decisions. Local MCP servers are in the project's `settings.local.json`, one of its own files |
| `shell-snapshots/` and `backups/` stay, being of no one project, and the plan says so; pictures in the temp folder stay | spending, daemon and debug logs and pasted pictures stay, and the plan says so |
| does not mention schedules or plugins | both stay, and the plan says so |
| exit 1 with no state for the path, and with a `Couldn't delete` list, after deleting the rest | the same |

What the changelog repaired, tested here from the start: a project with a similar
name (`my_app`, `my-app`) stays; folders below count; a linked `projects/`, project
folder or history file is not deleted through and is reported; worktrees outside the
folder are named; questions are readable when stdout is redirected; without a terminal
it ends instead of waiting; prompts with U+2028 go too.

The documentation says nothing of sessions that run. OnlyBash refuses then: its daemon
would write their files again.

Nor does it say who may delete, or what a home folder counts for. Here a command of the
agent only lists, and the home folder counts without the projects below it: with
`--yes` one word would otherwise delete all of them.

Two answers stay because deleting them would allow more. A project MCP server approved
by name, with no record of what it was, is taken as it is now
(`checkMCPApprovals`), so a changed command would run without a question. The choice
of a sandbox is kept in the user's folder, not in the project as in Claude Code; without
it commands would run outside of it.

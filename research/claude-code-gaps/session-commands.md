# Commands for the session itself (card #422)

From Claude Code's public documentation, read on 24 December 2026
(`commands`, `permissions`, `sandbox-setup`, `agent-view`, `sessions`, `hooks`).

| Command | What the documentation says |
| --- | --- |
| `/background [prompt]` (`/bg`) | "Pass a prompt to send one more instruction before detaching". An answer in progress goes on in the background |
| `/stop` | stops the background session you are attached to; the transcript is kept; `/exit` leaves without stopping |
| `/config [key=value …]` (`/settings`) | several pairs at once; `--help` lists the keys; settings that need a confirmation cannot be turned on this way |
| `/debug [description]` | turns debug logging on from there, and the model reads the session's log |
| `/list-agents` (`/peers`) | this session's name first, then subagents, then other sessions with state and folder |
| `/tasks` (`/bashes`), `/stats` | two names for one command; `/stats` is `/usage` opened on Stats |
| `respawn <id>`, `--all` | restarts a session, running or stopped, on its saved conversation; `--all` the running ones |
| `/cd <path>` | the conversation stays, the folder's CLAUDE.md is loaded, an unknown folder brings the trust question, and a no stays where it is. The new folder's settings, rules, hooks, `.mcp.json` servers (with the same approval), plugins, skills and subagents apply; its variables come on top of the old folder's; the old project's servers are disconnected and its additional folders replaced, those of `--add-dir` and `/add-dir` stay. `--resume` finds the session from the new folder. Tab completes folders |
| `/sandbox` | a panel with the modes "Sandbox commands, with auto-allow", "Sandbox commands, with regular permissions" and "No sandbox", a check mark at the one in use; kept for the project in `.claude/settings.local.json`; says `✓ Sandbox enabled with regular bash permissions`; with a program missing only a Dependencies tab |

`Cd` rules are for `/cd` only. A bare `Cd` in `deny` turns it off. A pattern in
`deny` is compared with every spelling of the target, each link on the way
included. Any `Cd` rule in `allow` makes the allow rules a list of all that is
allowed, compared with the resolved target. The whole path must match: `*` is one
segment, `**` crosses them, a `/**` at the end is also the folder itself, and
`**/x` is looked for below the current folder.

OnlyBash keeps the `/sandbox` choice in the user's folder instead: a command in the
project could write the project's file.

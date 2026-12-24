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

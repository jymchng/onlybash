# What a command of the agent may approve or delete

From Claude Code's public documentation (`permission-modes`, `cli-reference`,
`agent-view`), read on 25 December 2026. The installed program was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `bypassPermissions` "disables most permission prompts and safety checks". A list names what still asks or is refused in every mode; commands that change Claude Code's own trust, settings or conversations are not in it | the same mode, but `hooks approve`, `deny` and `revoke`, `mcp approve`, `trust`, `plugin configure`, `rm --on-host` and `purge` change nothing in a command that OnlyBash runs |
| `claude rm` and a second `ctrl+x` take a session off the list; "the conversation transcript stays" | `onlybash rm` the same, also for the agent. The second `ctrl+x` deletes the conversation, so its route, `DELETE /v1/sessions/{id}`, is the person's |

Where OnlyBash itself deletes, looked up on 25 December 2026. Subagents, background
sessions, agent teams, workflows and the clean-up by age work inside the daemon and
send no request. The program below a session does send one, after
`onlybash -p --no-session-persistence` and for a session it made for a run that did not
start; the daemon tells these by their tasks. `rm` for a session on another host only
forgets it here.

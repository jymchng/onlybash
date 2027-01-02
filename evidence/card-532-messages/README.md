# Subagents of one conversation write to each other (card #532)

The program of this branch, built, in tmux at 100 and 60 columns (30 rows) with a stand-in model. The conversation is in
`bypassPermissions` mode. `.txt` is the plain screen, `.ansi` the same with its colours. Each walk is one prompt that has the model
start two subagents.

| File | Shows |
| --- | --- |
| `*-1-message-to-main` | `look at it` (`permissionMode: dontAsk`) wrote to `main`: a row of its own with the message, not a prompt of the person |
| `*-2-refused-by-a-looser-agent` | Down, Enter on `careful`, Ctrl+O: its message to `build it`, which is at work in bypass mode, was refused. The refusal of its own `sleep 4` above it is its mode |
| `*-3-stopped` | `read a` and `read b`, in one mode, only thank each other: after 10 messages the next one is refused, and the conversation says who was stopped and why |

"Heard: …" is the stand-in's answer: it repeats what it was sent.

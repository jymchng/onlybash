# A subagent that the daemon's stop cut short

The real binary in tmux, with a temporary home and a stand-in model. Between 01 and 03 the daemon got `kill -9`.

- `01-an-agent-works`: a subagent works in the background.
- `03-the-next-turn-is-told`: the next prompt starts a new daemon; its turn is told once, with the subagent's name (also at 60 columns).
- `04-it-goes-on`: `send_message` to the session that the notice names has the subagent go on.

`.txt` is the screen as read, `.ansi` the same with colours (`cat` it).

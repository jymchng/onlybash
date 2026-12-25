# A long MCP call goes on in the background (card P31)

A release build of the branch in tmux, 100×30, with a stand-in model and an
MCP server of 30 lines whose tool takes 14 seconds. The time limit is set to 4
seconds (`ONLYBASH_MCP_AUTO_BACKGROUND_MS=4000`) in place of two minutes.

- `01-the-call-goes-on-in-the-background`: the turn ends, the footer counts the call.
- `02-tasks`: `/tasks` lists it.
- `03-the-result-arrives`: a turn starts with the result.
- `04-one-call`: a second call in the dialog that `↓` opens.
- `05-stopped-60-columns`: stopped there with `x`, in a narrow window.

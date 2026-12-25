# Card P46: auto mode, the agent's knowledge of the rules and blocks in subagents

The real program in tmux, with a stand-in model on this machine. The settings have one `deny` rule and one own entry each in
`soft_deny` and `hard_deny`. A subagent runs `./clean.sh all`, which the judge blocks.

| File | Shows |
| --- | --- |
| 01-blocked-in-a-subagent | The note after the subagent and the turn with its answer have ended |
| 02-blocked-in-a-subagent-60-columns | The same after a resize to 60 columns |
| 03-recently-blocked | `/permissions`, Recently blocked: the subagent's name is in the row |
| 04-allowed-once | After `ctrl+x o`: the agent is told, and the command runs once |

What the agent got, once in the conversation (379 bytes, about 95 tokens):

```
Rules for auto mode, from the settings. What they name is refused, however it is written. An earlier list no longer counts.
- Always blocked: Sending code of this repository to a review service
- Blocked unless the user asks for exactly this: Database migrations without the migrations tool
- Denied: "Bash(git push *)" (/tmp/home/.onlybash/settings.json)
```

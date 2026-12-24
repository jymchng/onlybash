# Card #409: the fields of agent files

The real program in tmux with a stand-in model and a temporary home. `agents` starts two agents
whose files are in `~/.claude/agents`: `scout` (`maxTurns: 2`, `color: green`) and `critic`
(`color: purple`, `skills: [conventions]`, `memory: user`, and a server written out in `mcpServers`).

| File | Shows |
| --- | --- |
| 01-before-panel-100 | before: both rows are grey, and `scout` runs without an end |
| 02-panel-colours-100 | mark and name have the colour of the file (see the `.ansi`) |
| 03-panel-colours-60 | the same at 60 columns |
| 04-partial-answer-60 | `scout` stopped after 2 turns with a partial answer; `critic` had its skill and its notes |
| 05-resized-to-100 | the same after a resize from 60 to 100 columns |

"I was told" is the stand-in: it repeats what it found in the notices of the two agents.

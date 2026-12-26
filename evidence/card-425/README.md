# Card 425: a subagent's model for one call, and a limit

The real binary of this branch in tmux, with a stand-in model on this machine that lists `claude-opus-4-7`,
`claude-opus-5-5` and `claude-haiku-5`. The conversation runs on `claude-opus-4-7`. In the settings:
`"env": {"ONLYBASH_MAX_CONCURRENT_SUBAGENTS": "2"}` and `"deny": ["Agent(model:opus)"]`. The prompt `agents: NAME=MODEL …` has
the stand-in call the tool `task` once for each name. `.txt` is what is read, `.ansi` has the colours.

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `agents: reviewer=opus` | the rule refuses the call |
| 02 | `agents: helper=haiku Explore third` | two agents work, one of the three calls is refused. The calls of one message start at the same time, so any of them can be the third |
| 03 | `/tasks` | the model of each agent; the stand-in was asked for the same two models |
| 04 | | the same at 60 columns |
| 05, 06 | `↓`, `Enter` | the agent's page names its model, at 60 and at 100 columns |

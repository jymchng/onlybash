# A subagent's model, and how many run at once

Read on 2026-12-25 from the public pages `sub-agents`, `permissions`, `model-config` and `env-vars` (card #425).

- **Order:** the `model` of the call, the `model` of the definition (`inherit` too), `CLAUDE_CODE_SUBAGENT_MODEL`
  (`inherit` is the same as unset), the model of the conversation or agent that starts it. Before v2.1.251 the variable went first.
- **`CLAUDE_CODE_SUBAGENT_MODEL_FORCE=1`** puts the variable, or without it the conversation's model, before all of
  them, for teammates and workflow agents too. Not for a fork, and not for a skill with `model: inherit`. With FORCE
  alone Explore keeps its own choice.
- **The call** takes an alias, not a full id (here: both). An alias of the parent's own family is the parent's version.
- **`availableModels` blocks it:** the newest permitted of the family, else the variable's model, else the parent's; a warning says so.
- **`/tasks`** names the model on the row, with the effort if one was set for the agent (v2.1.242).
- **Rules:** `Agent(model:opus)` in `deny` and `ask` compares what the call says, not a full id, and never matches a call without `model`.
- **At once:** 64, with 4 GB of memory or less 32 (v2.1.349); `CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS`, a positive whole
  number, changes it. The message is `Concurrent subagent limit reached`. Forks and resumed subagents count and
  are not blocked. Sessions with ultracode are exempt (not here).

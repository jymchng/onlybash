# How a hook ends: exit code, JSON, `continue`

Read on 2026-12-28 from the public page `hooks` (card #456).

- JSON is read from stdout with every exit code. With a code other than 0 and 2 the fields decide, as with 0; without usable
  JSON it is an error that blocks nothing.
- Exit 2 blocks whatever the fields allow. The reason is the JSON's when that blocks as well, else stderr. `additionalContext`,
  `systemMessage` and `continue` beside it count.
- `Stop`, `SubagentStop`, `TaskCompleted`, `TeammateIdle`: exit 2 does not block when the script itself is missing (nothing on
  stdout, and stderr has `No such file` or `can't open file`): python ends with 2 then.
- `Elicitation`, `ElicitationResult`: `action` counts with exit 0 only.
- `continue: false` ends the turn after the hook, on every event of a turn, and goes before any decision. `stopReason` is
  for the person, not the model. In a subagent it ends the subagent.
- `Stop`, `SubagentStop`: `additionalContext` keeps the agent at work with that text, as a hook's feedback and not as an error. The limit
  of blocks in a row counts it.

Kept different: `continue: false` of `PreToolUse` also refuses the call. There the call runs unless the hook denies it; who wants to
stop does not want the command.

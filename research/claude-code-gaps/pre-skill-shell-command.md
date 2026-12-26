# `PreSkillShellCommand`

Read on 2026-12-26 from the public pages `hooks`, `skills` and `changelog` (card #436).

- Before a command that a skill runs while it loads, after the permission check, in `bypassPermissions` too. `PreToolUse` does not see these.
- Input: that of `PreToolUse`, and `command_name`, `command_source`, `invoked_by` (`user`, `claude`, `other`).
- It can only refuse: exit 2, `deny`, `decision: "block"`, and also `ask`, `defer` and any `updatedInput`. The skill loads with
  `[not run: blocked by hook: REASON]` in place of the output.
- All hooks answer before the first command runs. `continue: false` fails the skill: `Operation stopped by hook: REASON`.
- A hook that fails lets the command run, unless `onFailure` is `block`. `prompt` and `agent` hooks cannot run here and refuse what they match.
- The terminal says `Not run in /NAME` and `Ran anyway in /NAME`.
- Not here: the built-in reviews collect their diff with fixed git commands, which no hook sees; plugins' and own skills are covered.

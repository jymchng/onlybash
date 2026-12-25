# Auto mode's classifier

Read on 2026-12-24 for card #415, from Claude Code's public documentation only:
[permission modes](https://code.claude.com/docs/en/permission-modes.md),
[auto mode configuration](https://code.claude.com/docs/en/auto-mode-config.md),
[errors](https://code.claude.com/docs/en/errors.md),
[settings reference](https://code.claude.com/docs/en/settings-reference.md) and
[classifier billing](https://code.claude.com/docs/en/auto-mode-classifier-billing.md).

- Order: deny, ask and allow rules; then reads and edits in the working directory, free; then the classifier for everything else.
- Protected paths go to it even with an allow rule. Broad allow rules (all of Bash, interpreters, wrappers, package runners,
  Agent) are dropped in auto mode. `autoMode.classifyAllShell` suspends every allow rule for the shell.
- It reads the user's messages, CLAUDE.md and the tool calls. Tool results are left out, so that hostile text in a file or page
  cannot reach it. A boundary stated in the conversation counts as a block; it is lost when compaction removes the message.
- `autoMode.environment`, `allow`, `soft_deny`, `hard_deny`: prose. Read from user, managed and `--settings` only; the lists of several files add up;
  `"$defaults"` keeps the built-in entries. hard_deny > soft_deny > allow > a specific request of the user.
- Model: Sonnet 5, else the session's own; Sonnet 4.6 sessions use 4.6; `CLAUDE_CODE_AUTO_MODE_MODEL`.
- No verdict: an interactive session asks, `-p` denies. Not listed under Recently blocked.
- Three blocks in a row, or 20 in total, bring the questions back.
- Its requests are a row of their own in `/usage`.
- Subagents: the task is checked at the start, each call as in the main session, and the work at the end.

What OnlyBash took over, and what not: [PRD-080](../../docs/prds/080-auto-mode-judge.md).

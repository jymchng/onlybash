# PRD-080: Auto mode's judge

Status: implemented · Wave: — · Depends on: PRD-075, PRD-076 · Enables: —

Card #415. The product owner decided on 2026-12-24: "Always, in auto mode", closest to Claude Code. Sources, read that day:
[permission modes](https://code.claude.com/docs/en/permission-modes.md) (P),
[auto mode configuration](https://code.claude.com/docs/en/auto-mode-config.md) (A),
[errors](https://code.claude.com/docs/en/errors.md) (E),
[settings reference](https://code.claude.com/docs/en/settings-reference.md) (S) and the
[billing page](https://code.claude.com/docs/en/auto-mode-classifier-billing.md) (B).

## Problem

Auto mode, the default, has fixed rules only. They know `rm -rf` and writes outside the project; they do not know that a command
sends `.env` away or deploys to production, and a person cannot tell them in words.

## What Claude Code does, and what OnlyBash does

| Claude Code | Source | OnlyBash |
| --- | --- | --- |
| Rules first, then reads and edits in the working directory, then the classifier for everything else | P | The same, with the fixed rules between. The classifier there can approve what they refuse; here only what they refuse for reaching outside (below) |
| Broad allow rules are dropped in auto mode; `classifyAllShell` drops all for commands | P, A | They do not keep a call from the judge. What they allowed past the fixed rules, they still do, when the judge agrees |
| Writes to protected paths go to the classifier, whatever a rule says | P | The same for edits; a command that writes one needs a rule for the file, as before |
| It reads the user's messages, CLAUDE.md and the calls, not tool results | P | The same. The project's instruction files are marked: they can forbid, not permit |
| Lists `environment`, `allow`, `soft_deny`, `hard_deny`, `"$defaults"`; not from project files | A, S | The same. The built-in entries follow the documented lists in our words, shorter |
| Sonnet 5, else the session's model; `CLAUDE_CODE_AUTO_MODE_MODEL` | P | The same. The models that variable refuses there are not refused here |
| A subagent's task is checked at the start, and its calls | P | The same, also for a skill with `context: fork` that the model starts |
| A subagent's work is reviewed at its end | P | Not done: it would stop no call. Its report reaches the main agent as data, whose calls are judged |
| `/permissions`, Auto mode: shows and edits the entries, saved in the user settings; managed and `--settings` read-only | A | The same |
| No verdict: asked where a person can answer, else denied | E, B | The same, always; not counted and not listed |
| Three blocks in a row or twenty in total: asked | P | PRD-076; the judge's blocks count with the fixed ones |
| A mode switch during the check discards the verdict | P | The same |
| Classifier requests are in `/usage` | B | The same, and in budgets |
| `PermissionDenied` hook, `classifierContext`, `claude auto-mode`, `/auto-mode-setup`, server-side review | P, A | Not done |

## Design

- `internal/runtime/auto_judge.go`. `judge` calls `autoJudge` at the two places where auto mode would run a call: at its
  end, and for an allow rule that covers any code. A verdict is a refusal or nothing.
- **What moved from the fixed checks to the judge** (second PR; until then the judge could only stop what auto mode ran, as the
  card said): the words `curl`, `wget`, `nc`, `ncat`, `ssh`, `scp`, `git clone`, `pip install`, `npm install` and `go get`, which
  were refused while the network setting is off (now only where somebody turned it off, `Config.NetworkOff`; the default leaves it to the judge), and writes to files outside the project whose names are known. Claude Code leaves both to its classifier. Without a judge, without an answer from it, and
  for API tasks with an approval gate, the checks are as before. Not moved: destructive commands and `sudo`, protected files, OnlyBash's own
  folder and the managed settings under any name, approvals and trust, redirections to files not known beforehand (`judgeDecides`).
- **What the person said** is kept by the daemon (`Modes.said`), from prompts, messages typed during a turn and answers to questions; after a restart,
  from the stored prompts and `user.message` events (`typed_ids`). What was typed to a subagent, in `/subtask` or while it works, is kept
  with its session and goes to the judge of that subagent and of those below it, as `user_messages_to_subagent`. It is not read from the transcript, which the model can edit with a tool. Messages of
  other sessions (also from another machine, `?from_agent=true`), schedules, a skill's text, workflow notes, spawned sessions' prompts and a subagent's task are not the person's. Piped text is marked.
- **Data, not instructions:** the facts are one JSON object in one message, so no text can pose as another part. The
  system prompt says who wrote what. No tool result is in it.
- **The answer** must be one JSON object with one `decision`, `allow` or `block`. Everything else is no verdict.
- Remotes are read from the repository's config when the first call of a conversation is judged; one added later is not trusted.
- Each request is an `auto_mode.check` event.

- `a` in Recently blocked makes an allow rule from a command. Claude Code has no such key; the card asks for it. A rule that
  would allow more than the shown command is not offered (`*`, or a line with several commands).
- Inventory (`cmd/onlybash/testdata/inventory.golden`): five settings keys are new, `autoMode.environment`, `autoMode.allow`,
  `autoMode.soft_deny`, `autoMode.hard_deny` and `autoMode.classifyAllShell`. No command or flag changed.

## Limits

Named for the person in [configuration.md](../configuration.md#auto-mode). Besides: answers to the agent's questions are forgotten when the daemon
restarts, and with them limits stated there; what was typed to a subagent does not bind the main agent, which gets it only as a report; a subagent on a model of its own that is not Claude is judged by that model; `sandbox.network: false` in an agent's definition is stored like one that does not name it, so it does not count as turned off; a web fetch in auto mode no longer runs beside others, as a block can lead to a question.

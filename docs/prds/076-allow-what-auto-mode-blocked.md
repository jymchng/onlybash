# PRD-076: Allowing what auto mode blocked

Status: implemented · Wave: — · Depends on: — · Enables: —

Card #147. The product owner decided on 2026-12-23: follow Claude Code. Sources, read that day:
[permission modes](https://code.claude.com/docs/en/permission-modes.md) (P),
[auto mode configuration](https://code.claude.com/docs/en/auto-mode-config.md) (A),
[settings reference](https://code.claude.com/docs/en/settings-reference.md) (S) and the
[changelog](https://code.claude.com/docs/en/changelog.md), version 2.1.347 (C).

## Problem

Auto mode, the default, refuses a risky command and never asks. The person who wants the command has to run it by hand or
change the mode for everything.

## What Claude Code does, and what OnlyBash does

Claude Code's auto mode asks a classifier model about an action. OnlyBash decides by fixed rules (`commandSensitive`), so
"blocked" here means that a rule matched. In auto mode those rules match commands, and edits of the files that hold the
person's own approvals.

| Claude Code | Source | OnlyBash |
| --- | --- | --- |
| "lists the action in `/permissions` under the **Recently blocked** tab, where you can approve the action so Claude may retry" | P | The same. The newest 20 per session, held by the daemon |
| "Press `r` to approve the action and let Claude retry it"; `Enter` approves for later or takes an approval back; `Esc` closes and applies; "`Ctrl+C` twice" discards | A | The same keys; an `Enter` row is approved also when another row has `r`. With `r`, an idle conversation goes on at once; if a turn was running, the person sends a message after it |
| "Go by the command or input, not the row's description" | A | The selected row's whole command is shown below the list; characters that could hide something are shown as escapes |
| "This row can't be approved here", when it "can't show all of its command or input" | A | The same text: for refusals by a deny rule or the sandbox, edits (the row has the path, not the change), commands over 8 KiB, and commands that do not fit the window. Refused edits count as blocks but are never asked about |
| "doesn't add a permission rule. In auto mode, a retried action goes through the check again, so it can be blocked again" | A | No rule is added. The approval allows exactly that command, once. OnlyBash's check gives the same verdict each time, so a retry that went through it again would never run |
| "if the classifier blocks an action 3 times in a row or 20 times total, auto mode pauses and Claude Code resumes prompting. Approving the prompted action resumes auto mode." | P | The same. The third block in a row, or the 20th in total, is a question instead of a refusal |
| "You can't change the thresholds"; "When Claude Code asks for your approval at 20 blocks total, it resets that count" | P | The same; no setting |
| "blocks count as in a row even when Claude reads files or runs a command your allow rules cover in between" | P | The same. A command that changes something and that auto mode let run, or an approval, ends the row |
| "`Claude Code will automatically block this request` after three blocks in a row, you have two minutes to answer"; "press the Up or Down arrow key" to keep it waiting | P | The same limit and keys. A draft in the prompt line or an open panel keeps it waiting too, because the arrow keys are not the question's then. The daemon keeps the time, so it also ends when the terminal is gone |
| "If the time runs out: Claude Code blocks the action and Claude keeps working … the next prompt in that run of blocks waits until you answer" | P | The same. The action is then on the Recently blocked tab |
| "If your non-interactive `-p` run has no permission host, Claude keeps working past a threshold. A blocked action … then runs only if a PermissionRequest hook allows it" | P | The same. `--permission-prompt-tool` is a permission host and is asked past a threshold |
| "a prompt to allow an action that auto mode blocked, shown when Claude stops without it … press `ctrl+x y` to always allow it or `ctrl+x o` to allow it once" | C | The same prompt and keys, above the input box |
| "**Always allow** for a shell command, Claude Code can also add a permission rule for that exact command"; "commands with pipes or `&&` can now be allowed for the session" | A, C | Always allow is for exactly that command, for the rest of the session. A lasting rule is added on the Allow tab, where its text can be seen: a `*` in a saved command would be a wildcard |
| `permissions.denyInsteadOfPrompting`: "denies a tool call that would otherwise wait on a prompt, and the turn continues"; "Scope: User or managed" | S | The same name, meaning and scope. Also "the turn ends after 20 consecutive blocked or refused calls" (P), and `ask_user_question` and `exit_plan_mode` are left out |
| Approvals stated in conversation | P | Not possible: no model reads the conversation to decide |
| The Auto mode tab, `autoMode.*` settings | A | The settings: PRD-080 (card #415), which adds the classifier and the tab |

## Rules

1. Deny rules come first. An action a deny rule refuses is never offered, and an approval given earlier does not pass one
   added later. An ask rule still asks.
2. An approval is for the exact text of one command in one session. One more space is another command.
3. Where there is no person, nothing asks and the refusal stays: `-p`, `--bg`, schedules, background subagents and what they
   start. `--bg` sessions are marked with the task metadata `unattended`; a prompt typed after attaching is not.
4. A foreground subagent of a conversation asks its person, as its other permission prompts do. Its blocks are its own
   session's and are not in the main conversation's list.
5. API tasks with an approval queue are unchanged: a risky action goes to the queue.
6. This PRD touches auto mode only. A dangerous removal (PRD-075) is decided before it: it is never listed here, no
   approval of this PRD lets one through, and with `denyInsteadOfPrompting` it is refused in every mode.

## Design

- `internal/runtime/auto_blocks.go`: per session, in `Modes`: blocks in a row, blocks in total, the recent list, one-time and
  session approvals. `judge` calls it where it used to refuse.
- The question is a normal permission question with `action: "auto_mode_block"` and, for the first in a row,
  `timeout_seconds: 120`. `POST /v1/approvals/{id}/hold` stops the clock. When it runs out the approval is `expired` and
  `question.answered` carries `"expired": true`, which closes the dialog in every terminal.
- `GET /v1/sessions/{id}/blocks` lists; `POST /v1/sessions/{id}/blocks/{block_id}/approve` approves
  (`{"always": true}` for the session).
- The inventory goldens (PRD-036) gain these three routes and the setting `permissions.denyInsteadOfPrompting`.

## Limits

- Counts, the list and approvals are in memory: a restart of the daemon forgets them.
- The commands that reach the API can approve through it, as they can answer any other prompt there today. The API is
  open to programs of the same user that have its token; auto mode is not a sandbox.

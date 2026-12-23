# PRD-074: Keep an approval for the project

Status: implemented (card #143) · Wave: — · Depends on: 070 · Enables: —

Research: [054, update of 2026-12-23](054-other-harnesses-study.md#update-2026-12-23);
Claude Code [permissions](https://code.claude.com/docs/en/permissions) ("Yes, and
don't ask again" is kept per repository and command);
[Qoder CLI 1.2.3](https://changelog.qoder.com/cli) (the dialog names the scope and
the settings file).

## Problem

1. "Yes, and don't ask again for `go test` commands this session" is forgotten
   when the session ends or the daemon restarts (`permissionQuestion`,
   `internal/runtime/permissions.go:341`; the answer is kept in memory by
   `Modes.allow`). The same question comes back in every session.
2. A lasting rule needs `/permissions allow Bash(go test:*)`
   (`internal/tui/turn_cmds.go:314`): the person has to know the command, the
   syntax and how wide the rule should be, while a question is waiting.
3. For `cd web && go test ./...` today's answer covers `cd`, the first part
   (`ruleKey` uses `firstSegment`), so the next `go test` asks again.

This concerns the modes that ask: manual and accept edits, and ask rules. Auto
mode, the default, refuses instead of asking.

## Goal

The prompt offers to save the rule for this project, shows the exact rule and
its file, and saves nothing wider than what it shows.

## Non-goals

- Saving for all projects, saving a "no", or editing the rule in the prompt.
- Saving file edits: accept-edits mode exists for that.
- Prompts in auto mode, and approvals to leave the sandbox (PRD-061).

## Design

### 1. The choice

A third choice, before "No", which stays last because Esc picks the last one
(`internal/tui/questions.go:154`):

```text
  Yes
  Yes, and don't ask again for `go test` commands this session
  Yes, and don't ask again in this project
      saves Bash(go test:*) in .onlybash/settings.local.json
  No, and tell OnlyBash what to do differently (esc)
```

The second line of the choice is the option's `Description`, which the TUI
already draws.

### 2. The rule

| Action | Rule |
| --- | --- |
| A program with subcommands (`twoWord`: `git`, `go`, `npm` …) | `Bash(go test:*)` |
| The same, when the subcommand runs any code (`go run`, `npm exec`, `docker run`, `uv run` …) | the exact command |
| Any other command | the exact command |
| `cd DIR && …` before one of these | the whole line, with the last part as above |
| A web page | `WebFetch(domain:example.com)` |
| A web search | `WebSearch` |
| An MCP tool | its full name |

A program with no subcommand gets the exact command, because `Bash(rm:*)` or
`Bash(python3:*)`, kept for good, would allow nearly everything.

### 3. When it is offered

Only if the rule, tried with `decide`, would have allowed this very call. That
one check covers lines with several different commands (one rule must cover
every part), command substitution and ask rules that win anyway. It is also not
offered when:

- the command is risky (`sensitive`) or touches the person's approvals
  (`touchesApprovals`);
- the command contains `*` or a line break: a rule cannot say that exactly;
- there is no project folder, the server is not the per-user daemon, or
  `--setting-sources` leaves out local settings;
- git tracks `settings.local.json`: its allow rules do not count.

### 4. Saving

The server gives the runtime a `SaveRule` function for the task's settings
folder (`settingsDir`, `internal/server/worktree.go:54`), so a run in a worktree
saves to its project. It calls `config.EditPermissionRule`
(`internal/config/settings.go:1152`), as `/permissions` does.

The rule also joins the rules of the current run, under a lock, since tool calls
can run in parallel. It does not use `Modes.allow`, whose key is the program's
prefix and so would be wider than an exact rule. Later turns read the file.

If saving fails, the command still runs, because the person said yes, and the
transcript shows why nothing was saved. This includes PRD-070's refusal to
write to a file nobody has trusted.

### 5. Undoing

`/permissions` already lists the rule with its file and can delete it.

## Alternatives

- **Make the existing choice permanent.** Claude Code does, but here its text
  has always said "this session".
- **Save to the committed file.** Its allow rules do not count, on purpose.
- **One rule per part of a line**, as Claude Code saves. In OnlyBash one rule has
  to cover every part, so two saved rules would not allow the line again.

## Compatibility

Clients of the API see one more option in a `question.asked` event. "Yes", the
session choice and "No" keep their text, and "No" stays last. Files and rules
keep their format.

## Security

- Only a person's answer saves a rule. Neither `--permission-prompt-tool` nor a
  hook can.
- A command in the prompt comes from the model. The rule is shown in full with
  control characters written out; a rule too long for the line is not offered,
  so nobody approves what they cannot see.
- `npm run:*` allows every script in `package.json`, which the agent can edit.
  The session choice has the same reach today; here it lasts, and the docs say so.
- Deny and ask rules still win.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S74-1 | The rule for each row of section 2; each one allows its own command and not `rm -rf /`, `go test; curl x` or another subcommand | `internal/runtime/save_rule_test.go` |
| S74-2 | Not offered: each case of section 3 | `internal/runtime/save_rule_test.go` |
| S74-3 | The answer saves once, applies to the next call of the same run and to a new session | `internal/server/save_rule_test.go` |
| S74-4 | A worktree run saves to its project | `internal/server/save_rule_test.go` |
| S74-5 | A failed save runs the command and says why; the untrusted-folder refusal of PRD-070 | `internal/server/save_rule_test.go` |
| S74-6 | Esc still means "No"; the description is drawn at 60 columns | `internal/tui/questions_test.go` |

## Acceptance

In manual mode: approve `go test ./...` for the project, restart the daemon,
start a new session, and `go test ./internal/config` runs without a question,
while `go build` asks. `/permissions` shows the rule and deletes it.

## Rollout

One PR, after PRD-070 is merged. Docs: `configuration.md`, `tui.md`. **Later:**
the session choice for `cd web && …` (Problem 3) can use the same rule; a choice
for all projects.

## As built

Compared again with Claude Code's [permissions page](https://code.claude.com/docs/en/permissions.md)
on 2026-12-23:

| Claude Code | OnlyBash | Why |
| --- | --- | --- |
| one saved rule for each part of a line that needs one, at most five; a `cd` inside the project needs none | one rule: the prefix when one part needs it, else the whole line exactly | one allow rule must cover every part here, so two saved rules would ask again |
| saves in the settings of the repository's root, or of the main checkout for any worktree | in the project folder's own settings; the project's for a worktree OnlyBash made | that is the file a run reads |
| writes `Bash(npm test *)` | writes `Bash(npm test:*)` | here `npm test *` does not cover `npm test` alone |
| an approval of edits lasts until the session ends | the same (accept edits) | — |
| no lasting choice when the prompt cannot show all it would allow | the same | — |
| saving replaces the session answer for commands | both are offered | the session answer existed; a rule for good should be a choice of its own |

Decided while building:

- A subcommand that **installs** what it is told (`npm install`, `go install`, `pip install`), or sets
  what git or npm will run (`git config`), gets the exact command, as those that run code do. The list
  is `runsAnything` in `internal/runtime/save_rule.go`.
- A line with a changed program is exact too: `CGO_ENABLED=0 go test`, `./bin/go test`.
- `$(…)` and backquotes are never saved, not even exactly: the same text can run something else later.
- A line with several commands (`npm ci && npm test`) is saved exactly, which covers it by definition.
- A rule longer than 200 characters is not offered; the TUI wraps a shorter one instead of cutting it.
- The prompt's `File()` asks git, and saving asks again: a file git tracks, or would, is never written.
- The session answer (Problem 3) names each kind of command in the line, at most five. A `cd` into the
  project is left out, except before `git`, which runs what a folder's repository configures.
- `permission.saved` (`rule`, `file`, `error`) records each saved rule.

Left out: nothing of the goals. The test of S74-3 starts a new session instead of a new daemon; both read
the rules from the file at the start of a turn.

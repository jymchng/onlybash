# PRD-075: Dangerous removals are always asked

Status: implemented · Card: #148 · Research: [critical paths](../../research/claude-code-settings/critical-paths.md)

## Problem

In bypass mode, or with `"allow": ["Bash(rm *)"]`, `rm -rf ~` ran without a word. One wrong or empty
variable in a model's command was enough to lose the home folder.

The product owner decided on 2026-12-23 to follow Claude Code: bypass mode asks in this one case. That
replaces the rule that bypass mode never asks.

## Behaviour

`rm` and `rmdir` on a critical path need a person's yes, for that one call. What counts, the outcome per
mode and the two switches are in [configuration.md](../configuration.md#dangerous-removals).

- Order in `judge`: a deny rule or a hook's deny, then this check, then bypass mode and allow rules. The
  sandbox's `autoAllow` and a `BashUnsandboxed` allow rule give way to it as well.
- Someone must be there: `-p`, `--bg` (`unattended` on the task), schedules and background subagents are
  refused, with the reason and what to do instead.
- The switches are read by the client from the environment it was started in and sent with each task.
  `Settings.ApplyEnv` refuses both names, so no settings file sets them.

## Design

- `internal/rmcheck` judges text: `Check(command, Env) string`, the reason or `""`. It has a small shell
  reader (quotes, here-documents, nesting), follows `cd` and variables set in the same command, and never
  touches the disk. The operating system is a parameter, so Windows paths are tested anywhere.
- `internal/runtime/critical.go`: `permitCritical` decides per mode; `askOnce` puts one question to a
  person or the approval queue, without "don't ask again". Leaving the sandbox (PRD-061) uses it too, and
  so can card #147 for what auto mode blocked.

## Differences from Claude Code

| Claude Code | OnlyBash | Why |
| --- | --- | --- |
| plan mode asks | refuses | plan mode refuses every command that changes something; asking about the worst ones only would open a hole |
| a `PermissionRequest` hook may allow it | it may only refuse | the card: no hook approves one |
| a background subagent in bypass mode asks | refused | the card; nobody may be looking |
| auto and bypass prompts end after two minutes, and stop after three unanswered | the question waits | no question in OnlyBash has a time limit yet; one that vanishes while it is read needs a countdown on screen |
| auto: a classifier may decide | asks, or refuses | OnlyBash has no classifier |
| auto outside the terminal denies | an API task's approval queue is asked | the queue is a person, and is where such tasks ask everything else |
| "not ruled out" can appear without any `rm` | only when the unreadable text has the word `rm` | otherwise bypass mode would ask about unrelated commands |
| sandbox auto-allow can approve some inline scripts | never | simpler, and stricter |
| switches for substitutions, inline scripts and the time limit | none | the switch for bypass mode covers them; there is no time limit |
| switch off: a notice at each start | the same, in the conversation or on stderr with `-p` | — |
| `Remove-Item`, `cmd /c rd` denied in every mode | not checked | there is no PowerShell tool; `powershell -c` through bash is a miss |

## What it misses

Script files, `find -delete`, `rsync --delete`, other languages, a program name in a variable
(`$X -rf ~`), variables set elsewhere, text piped into a shell, aliases, symbolic links to a critical
folder. It is a net for mistakes. The command sandbox (PRD-060) is what confines.

## Tests

- `internal/rmcheck`: over 100 critical and over 60 ordinary commands, Windows paths, reasons, a fuzz target.
- `internal/runtime/critical_internal_test.go`: each mode against allow rules, hooks, session answers, the
  sandbox, nobody to ask, the background, deny rules, the switches.
- `internal/config/critical_env_test.go`: a settings file cannot set the switches.

All of them judge text. No test may run such a command, not even one that should be refused.

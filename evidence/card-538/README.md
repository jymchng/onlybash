# What Claude Code's newest releases brought (card #538)

Looked at on 30 and 31 December 2026. The newest release in the [public changelog](https://github.com/anthropics/claude-code/blob/main/CHANGELOG.md)
is 2.1.358 of 24 December, the one that [card #518](../card-518/README.md) had compared. **There is no entry after it.** So three things were looked at:

1. the corrections in 2.1.341 to 2.1.353 that #518 had left out: each in [changelog.md](changelog.md);
2. what changed in the documentation since 28 December;
3. rows of `docs/parity.md`, in the built program and beside Claude Code 2.1.355, the version installed here (its screen only).

OnlyBash was `dev` at d6a1921aa, on Linux. Both programs had a stand-in model.

## The corrections, 365 entries

| Status | Entries |
| --- | --- |
| not tried | 199 |
| does not apply | 117 |
| has | 37 |
| lacks | 2 |
| partly | 2 |
| on purpose | 2 |
| stricter | 2 |
| on hold | 1 |
| lacked | 2 |
| same there | 1 |
| together | 365 |

117 are about something OnlyBash does not have. 199 could be a fault here too and were not tried; they are listed by name, and are no proof of anything.

## The documentation, 28 to 30 December

238 [pages](https://code.claude.com/docs/llms.txt), compared with a [copy with history](https://github.com/ericbuess/claude-code-docs/tree/234bc64) of 28 December.
Almost everything is wording, links and notes about old versions that went. What says something about behaviour:

| Page | What it says | OnlyBash |
| --- | --- | --- |
| [goal](https://code.claude.com/docs/en/goal) | `claude -p "/goal …"` runs the loop in one call; a goal that cannot be met ends | lacked both; built |
| [mcp](https://code.claude.com/docs/en/mcp) | `mcp add` with a name that the scope has fails | replaced it silently; built |
| [mcp](https://code.claude.com/docs/en/mcp) | `/mcp reconnect plugin:x:y`; signing in again after a refused token; Clear authentication revokes the token | not tried |
| [plugins reference](https://code.claude.com/docs/en/plugins-reference) | `validate --strict` | lacked; built |
| [plugin marketplaces](https://code.claude.com/docs/en/plugin-marketplaces) | `--json` for `marketplace add`, `update`, `remove` | lacks; `add`, `install` and `update` need a person at a terminal on purpose |
| [sessions](https://code.claude.com/docs/en/sessions) | `claude -p --continue` also takes conversations that `-p` began; a folder added with `--add-dir` counts | has |
| champion-kit, claude-tag | new pages | does not apply |

## Twenty-four rows, tried

| Row in `docs/parity.md` | Tried | Result |
| --- | --- | --- |
| `/goal` | the sheet without a goal | same words |
| `/goal` with `-p` | `onlybash -p "/goal …"` | **wrong**: it was refused. Built |
| `/add-dir` | without a folder | **wrong**: prints how to use it; Claude Code opens a dialog that asks for the folder ([01](01-add-dir-without-a-folder.txt)). Row corrected |
| `/btw` | a question, its sheet | same; keys `c` and `f` too |
| `/context` | `/context` | same |
| `/diff` | at 100 columns | the dialog, as the row says; Claude Code asks for 110 columns |
| `/export` | the sheet | same two choices |
| `/memory` | the sheet | same parts, more files named |
| `/permissions` | the tabs | same tabs; the last two are the other way round |
| `/skills`, `/tasks` | the sheets | same |
| `Ctrl+R` | the list | same keys; ours opens with this project, as the row says ([02](02-ctrl-r.txt)) |
| `Ctrl+S` | stash, send something else | **wrong**: the draft did not come back by itself. Built |
| `↑`, `Ctrl+O` | with a half-written draft | it is back ([03](03-draft-after-ctrl-o.txt)) |
| `/clear` | a message sent after it, while a turn runs | goes to the new conversation ([04](04-message-after-clear.txt)) |
| `!` | two messages typed while the command runs | **wrong**: they start at once and the model answers them before the command's output is there ([05](05-messages-during-a-shell-command.txt)); 2.1.355 holds them back. Built on 2 January 2027 ([together](together/README.md)) |
| `Esc Esc` | letters typed over the list | they go into the prompt ([06](06-typed-over-the-rewind-list.txt)) |
| `Ctrl+_` | after a paste | takes the paste, leaves the words |
| questions | three lines pasted as the answer | the model gets all three; the row shows two of them ([07](07-three-pasted-lines.txt)) |
| `mcp add`, `remove` | the same name twice | **wrong**: replaced silently. Built |
| `--system-prompt`, `--tools ""`, `--no-session-persistence`, `--add-dir` | with `-p` | right |
| `purge` | two folders with similar names; a folder that cannot be read | right |
| `.claude/rules` | with links that lead nowhere | right |
| the arguments of a skill | `$20`, `$0`, `$ARGUMENTS[10]` | right |
| `Bash(…)` in `deny` | a quoted heredoc that names the command | **stricter** than Claude Code since 2.1.349: refused. Row says so now |

The four repairs are pull requests of their own: `/goal` with `-p`, `mcp add` and `remove`, `plugin validate`, and the stash.

## Files

`cli.txt`, `cli2.txt`, `cli3.txt`: what `probe/cli.sh` printed with `steps.sh`, `steps2.sh` and `steps3.sh`. In `cli.txt` the parts 16 (a wrong tool name in the probe) and 20 (`--strict`
unknown) say nothing about OnlyBash's answer to the point in their title. The numbered screens are from `probe/tm.sh` with `walk.steps`, at 100 columns; `.ansi` has the colours.

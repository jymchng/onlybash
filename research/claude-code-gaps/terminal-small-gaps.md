# Small gaps of the terminal interface

From Claude Code's public documentation (`settings`, `tools-reference`, `goal`,
`commands`, `keybindings`, `env-vars`, `hooks`, `statusline`, `terminal-config`,
`changelog`), read on 25 December 2026. The installed program was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| `askUserQuestionTimeout`: `60s`, `5m`, `10m`, default `never`; user and managed settings; countdown in the last 20 seconds; a key starts it again; stands still while the window has the focus; not in screen reader mode | the same |
| `/goal` takes 8,000 characters (changelog; the page still says 4,000); "Goal ended by its own stop rule" with the reason when only a limit in the goal ended it | the same; the checker is told turns and time |
| `/cd`: matching folders while a path is typed, Tab accepts | the same |
| `keybindings.json` contexts of dialogs; a bare letter is text in a text field | the same where the dialog exists; no Attachments, AbovePrompt, Pane, Agents |
| `CLAUDE_CODE_SYNTAX_HIGHLIGHT=false`: no colours of code in diffs; Ctrl+T in `/theme` | the same, as `ONLYBASH_SYNTAX_HIGHLIGHT` ([the naming rule](../../docs/env-vars.md)) |
| `/focus` and `viewMode`: the last prompt, one line for the tool calls, the last answer | done with card #460, also `verbose`, `autoScrollEnabled` and `maxProseWidth`: the view is made of the drawn blocks when it is shown |
| `/terminal-setup`: writes Shift+Enter into the settings of VS Code, Cursor, Alacritty, Zed | missing; Ctrl+J works everywhere |
| `rate_limits` in the status line's input: used percentage and reset per window | not possible yet: no provider's answer is read for the percentages |
| Notification kinds `elicitation_dialog`, `elicitation_url_dialog`, `quota_auto_resume_fired`, `_stale`, `_disabled` | the same |
| Notification kind `auth_success` | missing: it belongs to `/login` |

## Settings of the screen that had no effect (card #473)

Read on 2026-12-28 in the public settings reference (`code.claude.com/docs/en/settings-reference.md`) and the changelog.

- `footerLinksRegexes`: user or managed only. Objects `type: "regex"`, `pattern`, `url`, optional `label`; `{name}` is filled from
  named groups. Matches tool results (file contents and fetched pages too) and answers. How many badges show is not said.
- `externalEditorContext`: only in `~/.claude.json`, off by default; in `/config` "Show last response in external editor". The last
  50 lines of the answer as `#` lines, a cut is marked, only the text below the marker line is sent.
- `spinnerTipsOverride`: `tips` (texts, or `id`, `text`, `cooldownSessions` 0 to 1000, `priority` -10 to 10), `tipsFile` (256 KB, absolute
  or `~/`), `label` (40 characters), `excludeDefault`. 200 tips. Files add up; project files give plain texts only, always with `Tip`.
- `idleCompaction`: on by default, row "Idle compaction" in `/config`. One-hour cache, 200,000 tokens
  (`CLAUDE_CODE_IDLE_COMPACT_MIN_TOKENS`, at least 100,000), about 54 minutes after the last request. The line begins with
  `Compacted while idle, before the prompt cache expired`. It also turns off the summary on resume. A later version stopped it from
  repeating after every pause while freeing almost nothing.
- `precomputeCompactionEnabled`: a summary in the background before the context is full; each counts as usage; some plans only.
- `bashEditDiffEnabled`: records which files changed in a git repository while a Bash command runs, shows their diff, and gives the
  list to PostToolUse hooks. A `true` counts from user settings, `--settings` or managed settings.
- `diffTool`: `~/.claude.json`; shown only while an IDE is connected.
- `tui`: `default` or `fullscreen`, written by `/tui`.

# Claude Code's accessibility options

Read on 2026-12-24 in its public documentation:
[Use Claude Code with a screen reader](https://code.claude.com/docs/en/accessibility),
[settings reference](https://code.claude.com/docs/en/settings-reference),
[environment variables](https://code.claude.com/docs/en/env-vars).

| Claude Code | OnlyBash (card #357) |
| --- | --- |
| `--ax-screen-reader`, over `CLAUDE_AX_SCREEN_READER`, over `axScreenReader` (user, managed or `--settings`; never a project's) | the same |
| `[Screen Reader Mode: on via flag]`, then 3 s before the prompt, any key ends it (`CLAUDE_AX_STARTUP_QUIET_MS`) | the same |
| "Screen reader mode is off: project settings can't turn it on" | the usual warning for a project's key that is not used |
| labels `you:` `claude:` `thinking:` `tool:` `tool error:` `error:` `warning:` `Permission Required:` `Cost:` | the same, with `onlybash:`; the TUI shows no thinking |
| tables as `Header: value`, diffs line by line with `+` and `-` | the same |
| only the characters that change on the prompt line; deleted words read out | the same |
| menus as numbered lists, "Select with numbers", `y`/`n` | permission prompts and questions; other lists read the row the arrow keys go to |
| `[plan mode on]` after Shift+Tab | the same; also after a command |
| bell: reply done, prompt waiting, tool over 5 s | the same |
| OSC 133 marks, not in WezTerm | the same |
| `CLAUDE_AX_PREPARK_MS`, `CLAUDE_AX_ANNOUNCEMENT_HOLD_MS` | not built: fine tuning, off or short by default |
| `CLAUDE_CODE_ACCESSIBILITY=1`: a real cursor for screen magnifiers | not built |
| `prefersReducedMotion` in any settings file | the same |
| themes: dark, light, `-daltonized`, `-ansi`; no high-contrast one | the same; the colours are held to WCAG AA by a test |

Issue #58 asked for `--accessible` and `accessibility: true`. Claude Code's names win.

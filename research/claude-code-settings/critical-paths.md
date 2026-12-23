# Claude Code: critical-path removals

Source: <https://code.claude.com/docs/en/permission-modes.md>, sections "Critical paths" to
"Remove-Item in PowerShell", read 2026-12-23. From the documentation only; not tried in the product.

- `rm` and `rmdir` on a critical path are never approved by an allow rule or a `PreToolUse` hook. Deny
  rules still refuse.
- Critical: `/`, what is directly in it, home, the working folder and its parents, Windows drive roots
  and their top level; an additional folder only by a glob (`DIR/*`). Also `"$DIR"/*`, `"$TMPDIR/mnt"`,
  `D=$(pwd); rm -rf "$D"`, `rm -rf "$(cmd)"`, `~/$(cmd)`, `"\\"`, volume GUID paths, `logs/*/*`,
  `logs/*/`, `cd logs && rm -rf a/*`. `"${DIR:?}"/*` passes.
- It looks into `( )`, `{ }`, `$( )`, backquotes, `<( )` and `sh -c`. A command it cannot parse counts:
  "Dangerous rm operation not ruled out — the shell may read this command differently than it was parsed".
- Mounted drives (`/mnt/c`, `/Volumes/USB/build`, `/media/alex`) count for a recursive `rm` or `/*`.
- Reason shown: `Dangerous rm operation on critical path: <path>`.

| Mode | Outcome |
| --- | --- |
| default, acceptEdits, plan | asks |
| auto | asks in the terminal, two minutes; denies elsewhere, and in background subagents |
| dontAsk | denies |
| bypassPermissions | asks in the terminal, two minutes; `-p`: `--permission-prompt-tool` decides, else denies unless a `PermissionRequest` hook allows |

- Any key stops the countdown. After three unanswered prompts it denies at once until the next message.
- `CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` turns it off in bypass mode, from the launch
  environment only; background sessions start without it. `CLAUDE_CODE_DISABLE_MOUNTED_DRIVE_RM_PROMPT`,
  `…_SUBSTITUTION_RM_PROMPT`, `…_INLINE_SHELL_RM_PROMPT` and `…_DANGEROUS_RM_TIMEOUT` turn off parts.
- PowerShell `Remove-Item` and `cmd /c rd` on system paths are denied in every mode, without a question.

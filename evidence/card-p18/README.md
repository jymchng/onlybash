# Card P18: small flags

The real program with a stand-in model and a temporary home. The project has an `AGENTS.md`, a skill
`greet`, and approved `Setup` and `SessionStart` hooks that write their name into `~/ran`. Before this
card each of these flags ended with "flag provided but not defined", except `--tools`, which left
unknown names out without a word.

| File | Shows |
| --- | --- |
| 01-safe-mode-print | the same question without and with `--safe-mode`; the hook ran once, for the first |
| 02-setup-hooks | `--init-only` runs both hooks and prints nothing; `--init` with the hook lines of stream-json; two refusals |
| 03-subagent-messages | `--forward-subagent-text`: the lines of the subagent carry the id of the call that started it |
| 04-other-flags | `--tools` with wrong names, `--permission-prompts` |
| 05-safe-mode-100 | the TUI in safe mode at 100 columns |
| 06-safe-mode-resized-60 | the same after a resize to 60 columns |
| 07-no-skill-in-the-menu-60 | `/greet` offers nothing |

The answers come from the stand-in, which says what it found in the request. The path of the project
is shortened in the captures.

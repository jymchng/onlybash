# Card #495: thinking, structured output and workflows by setting

The built program in tmux, with a made-up home and a stand-in model that answers in plain text.

| File | What it shows |
| --- | --- |
| `config-thinking-100.txt`, `-60.txt` | `/config` with `"alwaysThinkingEnabled": false` in the settings, at 100 and 60 columns |
| `config-workflows-100.txt`, `-60.txt` | the same with `"enableWorkflows": false` |
| `structured-output-error.json` | `onlybash -p hi --json-schema … --output-format json`: it ends after 5 answers that are not in the form, with Claude Code's subtype |

No request went to a real model. That a provider thinks less with the setting is not measured here; that the request says so is in `internal/server/thinking_test.go`.

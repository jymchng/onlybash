# `sandbox.credentials.files` and `envVars`

The built program in tmux at 100 and 60 columns, with a made-up home and a stand-in for the model. The settings hide the made-up file `~/.made-up/key` (`deny`) and the variable `NAMED_VALUE` (`mask`), which their own `env` sets to a made-up value.

| File | What it shows |
| --- | --- |
| `start-*.txt` | the start says that a masked variable is hidden instead |
| `run-*.txt` | a command that reads both gets neither, also in bypass mode |

Seen failing without the code: `TestSandboxCredentials`, `TestSandboxCredentialsOfClaudeCode`, `TestHiddenVariables`, `TestSandboxCredentialsInRuns`.

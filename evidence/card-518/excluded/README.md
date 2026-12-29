# sandbox.excludedCommands (card #518)

The built program with a stand-in model on Linux, in the sandbox `workspace-write`.

- `run.txt`: `touch` outside the project fails in the sandbox, works with `"excludedCommands": ["touch *"]`,
  fails behind another command that no entry covers, and with a list that only the repository has.
- `sandbox-panel-100`, `sandbox-panel-60`: `/sandbox` shows the list, at 100 and 60 columns.

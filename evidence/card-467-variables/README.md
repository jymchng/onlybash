# Card #467, third part: the environment variables

The program in tmux at 100 and 60 columns with a stand-in model on this machine. The shell has
`MCP_TIMEOUT=30s ONLYBASH_MAX_OUTPUT_TOKENS=many BASH_MAX_TIMEOUT_MS=6e5`.

| Files | What they show |
| --- | --- |
| `variables-01` | the stand-in sends nothing: after 23 seconds the screen says how long OnlyBash still waits for the answer to begin, 10 minutes in all |
| `variables-02` | `onlybash doctor` names the two that are not numbers; `6e5` is one |

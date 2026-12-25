# Card P48: start as one of your agent files

The built program in tmux at 100 and 60 columns, with a throwaway home, a stand-in model with fixed answers and
two agent files: `reviewer` (the person's; `tools: Read, Grep, Agent(scout)`, `permissionMode: plan`,
`initialPrompt: Look at main.go.`) and `theirs` (the project's, which was trusted before).

| File | Shows |
| --- | --- |
| `01` | `--agent nosuch` ends the start and lists the names |
| `02` | `--agent theirs`: the header names it |
| `03` | `--agent reviewer`: its first prompt is sent, plan mode is on |
| `04` | `/status`: "Runs as: @reviewer" |
| `05`, `06` | `onlybash -c` without `--agent`: still `reviewer`, and a command that writes is refused |

The instructions and tools that reach the model are checked in `internal/server/main_agent_test.go`.

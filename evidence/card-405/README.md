# Card 405: `/fork` and `/subtask`

The built program in tmux, with a home folder of its own and a stand-in model
that waits six seconds on a prompt with `wait:`. Each screen at 100 and at 60
columns, as text (`.txt`) and with its colours (`.ansi`, `cat` shows it).

| Screens | What they show |
| --- | --- |
| `01-*` | `/fork` before the first message |
| `02-*` | the menu |
| `03-*` | `/subtask`: the subagent's row under the prompt |
| `04-*` | a prompt meanwhile; the answer arrives and the conversation takes it up |
| `05-*` | `/fork` with a prompt while a turn runs |
| `06-*` | `/fork` without one: the copy waits |
| `07-*` | both copies in the agents hub |
| `11-*` | a skill with `context: fork` and `agent: looker`, typed: the turn ends at once |
| `12-*` | its answer arrives |
| `13-*` | a skill with `background: false`: the turn waits |
| `14-*` | and ends with the answer |

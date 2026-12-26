# Card #452: titles of conversations

The built program in tmux at 100 and 60 columns, with a stand-in model on this computer that lists
`claude-opus-5-5`, `claude-haiku-5-5` and `plain-1`. `titles-100.txt` and `titles-60.txt` hold what
tmux had as the title of the pane at each step. The folder is shortened to `/work`.

1. `01`: after the first prompt. The title came from one request to Haiku while the turn ran.
2. `02`: a permission prompt; the tab says `?`.
3. `03`: `onlybash --resume` lists the conversations by title. `04`: `onlybash --resume 'login button bug'`.
4. `06`: `/rename` puts a given name on the input rule and in the tab; a generated one is only in the tab.
5. `05`: the agents hub, after a run with `CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1` (no title, no request)
   and one with `plain-1` (first words, no request).

The stand-in counted two requests for a title, one for each new conversation with the Claude model.

The CLI inventory (`cmd/onlybash/testdata/inventory.golden`) gains one setting,
`terminalTitleFromRename`: the Claude Code key this card adds, so that only a `/rename` name
becomes the title of the terminal.

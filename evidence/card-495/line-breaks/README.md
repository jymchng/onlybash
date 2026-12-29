# Line breaks in the prompt and `/terminal-setup`

The built program in tmux 3.5a (`extended-keys on`) at 100 and 60 columns, with a made-up home and a stand-in for the model.

| File | What it shows |
| --- | --- |
| `line-breaks-*.txt` | one prompt whose lines were broken by Shift+Enter, Alt+Enter and `\` before Enter |
| `ctrl-*.txt` | the other keys work as before while the terminal writes them in the long form |
| `terminal-setup-*.txt` | `/terminal-setup` in the terminal of VS Code (by its variable): the binding was written into a made-up home |

Seen failing without the code: `TestPlainKeys`, `TestMoreKeysWithTheScreen`, `TestLineBreakKeys`, `TestShiftEnterInKeybindings`, `TestVSCode`, `TestZed`.

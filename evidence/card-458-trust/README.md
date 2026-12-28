# Card #458, second part: trusting a folder is a dialog

The program in tmux, 100 and 60 columns, with a stand-in model on this machine (no key, no
network). The project is a new git repository with `.onlybash/settings.json` (a hook),
`.onlybash/settings.local.json` (`apiKeyHelper`, `env`) and `.mcp.json` (a server). `.txt` is the
screen, `.ansi` the same with colours. "before" is the program of `dev`.

| Files | What was typed | What they show |
| --- | --- | --- |
| `before-01`, `before-02` | `hello there`, Enter | a line in the shell; the prompt counts as an answer and the program ends with 1 |
| `dialog-01` | `hello there`, Enter in the second before the program ran | the dialog waits, on the no |
| `dialog-02` | `yes, 1`, Enter | text is no answer |
| `dialog-03` | a second later Enter (it does nothing), then ↓ | the yes is selected |
| `dialog-04` | the window 20 columns narrower, 18 rows | what the folder holds gives way, the question does not; at 40 columns there is no room for any of it, so no yes |
| `dialog-05` | the window 8 rows high | no yes without the question in view |
| `dialog-06` | the window as before, ↓, Enter | the client opens |
| `dialog-07` | Ctrl+C twice | the shell has no trace of the question |
| `no-01` | Enter alone | a no: nothing started |

# Card #407: the transcript view and the missing keys

The branch's program with the stand-in model, at 100 and 60 columns. After two prompts (`run: seq 1 12; echo done` and
`run: ls /nope`) and a draft:

| File | Keys | What it shows |
| --- | --- | --- |
| 01 | `Ctrl+O` | the transcript: whole output, time and model of each answer |
| 02 | `{` twice | the prompt before |
| 03 | `/nope`, Enter | search |
| 04 | `?` | the keys of the view |
| 05 | `[` | all of it in the terminal's own scrollback |
| 06 | Esc, `Shift+↑` | the draft is still there; the effort went up |
| 07 | `Alt+T` | this model cannot do without thinking |
| 08, 09 | Esc, Esc | the draft is cleared |
| 10 | Esc Esc on an empty prompt | `/rewind` |
| 11 | `?` | the guide names a command for each key a terminal may not send |

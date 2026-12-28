# A plan changed in the editor, and carried out in a new conversation (card #460)

Taken in tmux from a build of this branch (on top of dev 7490666d), at 100x30, `03` at 60x24. A local stand-in answers in place of a model; home folder and project are temporary. `EDITOR` is a script that writes another plan of three steps over the file. `NN-name.txt` is the screen as text, `NN-name.ansi` the same with colours, to be shown with `cat`.

| Screen | Typed before it | Shows |
| --- | --- | --- |
| `01` | `Shift+Tab` to plan mode, `plan it` | the model's plan and the question |
| `02` | `Ctrl+G` | what was saved, in the box again, and nothing approved yet |
| `03` | window at 60 columns | the same there |
| `04` | `Enter` | the approval, and the model, which got the saved plan |
| `05` | with `"showClearContextOnPlanAccept": true`: `plan it` | the first answer clears the context |
| `06` | `Ctrl+G` | the saved plan |
| `07` | `Enter` | a new conversation: the stand-in counts the prompts that it was sent |

# Completion in shell mode, and output without an answer (card #460)

Taken in tmux from a build of this branch (on top of dev 13394fe9), at 100x30, `06` at 60x20. A local stand-in answers in place of a model; home folder and project are temporary. `NN-name.txt` is the screen as text, `NN-name.ansi` the same with colours, to be shown with `cat`.

| Screen | Typed before it | Shows |
| --- | --- | --- |
| `01` | `!echo first`, `!echo second`, then `!ec` | the beginning of a line |
| `02` | `Tab` | the newest `!` line that begins so |
| `03` | `Tab` | the one before |
| `04` | `Ctrl+U`, `cat ./src/` | a word with a slash opens the list of files |
| `05` | `Down`, `Down`, `Tab` | the name with a space is taken with a backslash |
| `06` | `ls ./src/`, window at 60 columns | the same list there |
| `07` | with `"respondToBashCommands": false`: `!echo first`, `!ls` | both outputs, no answer |
| `08` | `how many did you read` | the next prompt brings both to the model |

The stand-in says "You said: …" and cuts the text from the front; that is not OnlyBash.

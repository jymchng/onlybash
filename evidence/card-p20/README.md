# Card P20

The real program in tmux with a stand-in model, at 100 and 60 columns. `cat` an `.ansi` file to see its colours.

| Screen | Shows |
| --- | --- |
| 01 | The agent called `enter_plan_mode`; the first answer goes back to auto mode |
| 02 | With `Read(*.env)` and `Read(!sample.env)` in `deny`: `cat sample.env` ran, `cat prod.env` did not |
| 03 | A `PostToolBatch` hook ended the turn, and its reason |
| 04 | A `PreModelSwitch` hook refused a model |
| 05 | A `PreModelSwitch` hook asks before another one |
| 06 | `FileChanged` and `ConfigChange` hooks hear of a file changed during a turn; a block is told, the change stays |

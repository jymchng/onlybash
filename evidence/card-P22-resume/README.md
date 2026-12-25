# Card P22, part 3: pausing, resuming, saving

The real binary in tmux at 100 and 60 columns, with a temporary home and a stand-in for the model on this machine: its answers are fixed,
and the agent for issue 21 never ends by itself. Project and home lay in `/var/tmp/demo`, made for this. Before this
change `/workflows` had only `x` (`evidence/card-P22`).

| File | Keys | What to see |
| --- | --- | --- |
| 01, 02 | `f` | a phase; only its running agents |
| 03 | `r` | one agent started again: "(retry 1)" |
| 04, 05 | `p`, ← | the run is paused; finished agents keep their answers |
| 06, 07 | `p`, Enter | it goes on: two answers are kept, one agent works again |
| 08 to 10 | `s`, tab, tab, Enter | where to save; saved |
| 11 | `s`, Enter after the file was changed by hand | nothing is overwritten without a second Enter |
| 12, 13 | esc, `x` on the last agent | the run at its end; its result reached the conversation |
| 14 | `/tri` | the saved one is a command at once |

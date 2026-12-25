# Card P22, part 2: running a workflow

The real binary in tmux, at 100 and 60 columns, with a temporary home and a stand-in for the model on this machine: its answers are fixed,
its agents take 2 to 9 seconds. The project path is replaced by `/tmp/demo`. Before this change OnlyBash had no workflows: `/workflows` was an
unknown command and `.claude/workflows/` was not read.

| File | What was typed | What to see |
| --- | --- | --- |
| 01 to 03 | "Please use a workflow for issues 12, 14 and 21"; pgdown twice | the question, with the whole script |
| 04 | Enter | the run goes on beside the conversation; the footer counts it |
| 05 to 07 | `/workflows`, Enter, Enter, Enter | the run's phases, a phase's agents, an agent's prompt and result |
| 08, 09 | ←, ↓, `x` | one agent stopped; the run goes on without its answer |
| 10, 11 | | the run at its end; its result reached the conversation by itself |
| 12, 13 | `/triage [12, 21]`, a file of the repository; 2 | it asks in every mode; "don't ask again" |
| 14 | `/triage [12, 21]` | the run started by its name |
| 15, 16 | the file is changed, `/triage [12]`; 3 | it asks again; after No nothing starts |
| 17 | `/workflows` | all runs of the session |
| 18, 19 | `/exit` during a run; `onlybash --continue` | the run was stopped, and the conversation says so |
| 30 | `onlybash -p …` | a repository's file is refused, in bypass mode too; a script by the model runs and `-p` waits for it |
| 31 | `onlybash -p … --max-budget-usd 6` | the agents' cost counts, and the limit ends the run |

`100/` and `60/` have the same steps. Files 30 and 31 are plain output, with no width.

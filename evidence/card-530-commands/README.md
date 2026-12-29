# 300 turns that run a command in the same moment (card #530)

`TestCommands` of `test/load/turns`, 29 December 2026, GitHub's runners (4 processors), no real model.
"output" prints 5 MB, "children" starts 20 processes that live for 3 s, "endless" prints for 5 s.
Nothing changes on a screen, so there are no captures; what the model hears is below.

Without a limit (no process was left in any row; one run each). All 300 commands ran in each, but one of "children" in
the sandbox was told "could not be run: WaitDelay expired" although it had: the model might have run it again. That is
put right too, after this run (`TestACommandThatLeavesSomethingBehindHasRun`):

| command | sandbox | turn p50 / p95 | processes | daemon RSS, before | after | kept on disk |
| --- | --- | --- | --- | --- | --- | --- |
| echo | no | 2.0 / 2.1 s | - | 191 MB | 176 MB | 2 MB |
| echo | yes | 9.1 / 9.2 s | 56 | 186 MB | 184 MB | 2 MB |
| output | no | 6.1 / 6.5 s | 576 | 788 MB | 709 MB | 1.5 GB |
| output | yes | 14.6 / 15.8 s | 824 | 1,061 MB | 810 MB | 1.5 GB |
| children | no | 8.9 / 11.5 s | 2,770 | 212 MB | 201 MB | 2 MB |
| children | yes | 16.7 / 18.4 s | 2,472 | 190 MB | 207 MB | 2 MB |
| endless | no | 12.3 / 12.5 s | 861 | 911 MB | 927 MB | 4.7 GB |
| endless | yes | 19.1 / 20.3 s | 880 | 1,184 MB | 796 MB | 3.1 GB |

The times are of the run after; those before were the same within what two runs differ by. So is the
memory in most rows: "output" without the sandbox was 508 MB in one run after and 709 in another.

With few processes allowed (`ulimit -u`, about 700 more than ran already):

| command | sandbox | before | after |
| --- | --- | --- | --- |
| output | no | 63 commands "Cannot fork" | all ran |
| output | yes | 5 commands not run, others "Cannot fork" | all ran |
| children | no | **the daemon died, and all 300 turns with it** | it lives; in 261 the shell says "Cannot fork" |
| children | yes | **the daemon died, and all 300 turns with it** | it lives; 236 ran, 26 "Cannot fork", 38 were told that nothing was run |

In a container with `--pids-limit 1000` (measured only with the change): the daemon lives, all of "output"
ran, 290 and 292 of "children".

With 1,024 open files (`ulimit -Hn`) 300 turns at once stay too many, with or without the change: their own
connections and files take them. Before, about 170 of 300 echoes were told "too many open files" and 18 turns
failed; after, 250 were told and 35 turns failed; with output, all commands ran in both modes and 0 and 7
turns failed. The daemon now says at its start that the limit is low.

What the model hears when there is no room for 30 s: "command could not be run: nothing was run: N of the
N processes and threads that OnlyBash may have here are in use, and it waited 30s for some to end. Try
again later, stop what is not needed, or raise the limit (ulimit -u)".

`run.yml` is the workflow that ran it.

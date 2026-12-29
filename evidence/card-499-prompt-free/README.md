# Card #499, part 1: the prompt is free as soon as the answer is whole

The real program in tmux with a stand-in model. A `git` that takes 4.5 s stands
in for a large project: it holds the snapshot after the second prompt.

| | before | after |
|---|---|---|
| 2 s after the answer | 01, 07: still "Simmering…" | 04, 10: the prompt is free |
| the next prompt, 1.5 s later | 02, 08: queued | 05, 11: answered |
| `/rewind` at the end | 03, 09: `1 file +1 -1` | 06, 12: the same |

01–06 at 100 columns, 07–12 at 60.

The daemon is killed while that snapshot runs, and the conversation continued:
13–14 (100 columns) and 15–16 (60). The menu now has the rows that restore
files, and what the turn changed is named before anything is put back. Before,
both rows were missing and the list said "no code changes".

Last word to a free prompt, medians of 13 turns, load 15–22 on 4 processors:

| project | before | after |
|---|---|---|
| 300 files | 204–244 ms | 90 ms |
| 50,000 files | 586–604 ms | 94 ms |

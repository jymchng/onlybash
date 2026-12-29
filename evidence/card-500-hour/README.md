# One hour of turns (card #500)

29 December 2026, linux/amd64, 4 processors shared with other work (load 18 to 24), per-user store with a
state file, no real model and short texts. 16 conversations at once, each with a turn every 8 s and a new
conversation after ten turns. `nice -n 10`, `GOMAXPROCS=2`, `GOMEMLIMIT=300MiB`; the program is
card-500-turn-once before it was merged with v0.8.207, so without the change to the checkpoints.
"Live memory" is after a collection and goes up and down with the buffers for saving the state.

| minutes | turns | conversations | CPU so far | live memory | RSS | goroutines | files | state file |
|---|---|---|---|---|---|---|---|---|
| 0 | 0 | 0 | 0 s | 1.0 MB | 24 MB | 17 | 11 | 0.0 MB |
| 5 | 595 | 64 | 7 s | 13.7 MB | 46 MB | 100 | 89 | 0.9 MB |
| 10 | 1183 | 128 | 14 s | 4.9 MB | 39 MB | 164 | 154 | 1.5 MB |
| 15 | 1773 | 189 | 20 s | 7.9 MB | 45 MB | 240 | 221 | 2.1 MB |
| 20 | 2365 | 240 | 27 s | 11.3 MB | 46 MB | 288 | 269 | 3.1 MB |
| 25 | 2955 | 304 | 34 s | 31.1 MB | 63 MB | 376 | 343 | 3.1 MB |
| 30 | 3538 | 368 | 40 s | 19.8 MB | 62 MB | 435 | 410 | 4.5 MB |
| 35 | 4126 | 416 | 47 s | 22.7 MB | 65 MB | 485 | 461 | 4.5 MB |
| 40 | 4702 | 480 | 55 s | 22.4 MB | 60 MB | 555 | 526 | 6.5 MB |
| 45 | 5294 | 541 | 63 s | 16.2 MB | 55 MB | 586 | 575 | 6.5 MB |
| 50 | 5885 | 592 | 71 s | 25.7 MB | 63 MB | 641 | 625 | 6.5 MB |
| 55 | 6474 | 656 | 80 s | 24.6 MB | 63 MB | 713 | 690 | 6.5 MB |
| 60 | 7068 | 719 | 91 s | 25.2 MB | 64 MB | 766 | 754 | 9.6 MB |
ended after 1h0m1s: daemon 83 MB, 5005 MB available
--- PASS: TestHour (3621.34s)

What is in memory at the end, from the heap profile (it samples each 512 kB, so these are rough):

- task records: 5.6 MB, about 0.8 kB for each finished turn, and its prompt and answer, which were short here
- checkpoints: about 5 MB with their paths, 0.7 kB each. Here a turn makes one; a turn with tools makes
  one after each call of the model, and none was ever dropped. Now the newest 20 of a task are kept.
- goroutines and files: a socket for each conversation (`ONLYBASH_CONTROL_SOCKETS`). By the code there
  are 256 for the newest and up to 512 more that were asked for; this run ended below that sum.

The events of finished turns are not in memory. The hour was not run again with the change.

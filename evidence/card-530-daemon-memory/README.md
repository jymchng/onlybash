# The memory of a daemon that runs for weeks (card #530)

`TestDay` of `test/load/turns` on 29 December 2026, on GitHub's runners (4 processors), no real
model: ordinary turns, one after the other, each with a prompt of 1,000 bytes, an answer of 3,000
and commands that print 2,000 bytes each; a new conversation after ten turns. The last line is
the daemon that starts after them and reads everything. "Live" is after a collection; "most RSS" is
the most the process had, looked at every 0.1 s (at the start: the system's own mark).

| | before | after |
| --- | --- | --- |
| 2,000 turns with 5 commands: live / most RSS | 20 / 91 MB | 19 / 83 MB |
| the daemon that starts after them: most RSS, time | 228 MB, 1.2 s | 71 MB, 0.6 s |
| 20,000 turns with 1 command: live / most RSS | 137 / 622 MB | 93 / 247 MB |
| the daemon that starts after them: most RSS, time | 1,365 MB, 8.8 s | 438 MB, 4.8 s |

"after" was measured before the words that the judge of auto mode keeps were bounded too, which
were 16 of the 93 MB.

What was in the 137 MB, by the heap profile: 80 the prompts and answers of finished turns, 16 a
second copy of the prompts (the judge's), 41 all else: about 2.5 kB for each turn with what the daemon starts with, of which the
record of the task without its texts is a third, its checkpoints a quarter, and the numbers and
places of its events the rest. The 622 MB were a save that writes the state file whole: it was
put together in memory first. The 1,365 MB were the events of all conversations, read at once.

    go test -tags load -run 'TestDay$' -v ./test/load/turns -load.day 2000 -load.day.at 4 \
      -load.day.input 1000 -load.day.chunks 250 -load.day.calls 5 -load.profiles FOLDER

The new tests on `dev` before the change: "after many turns: the store holds 80 MB" (now under 40,
16 of them the texts used last), and "1009890 bytes of what people wrote are kept".
# The memory of a daemon that runs for weeks (card #530)

`TestDay` of `test/load/turns` on 29 December 2026, on GitHub's runners (4 processors), no real
model: ordinary turns, one after the other, each with a prompt of 1,000 bytes, an answer of 3,000
and commands that print 2,000 bytes each; a new conversation after ten turns. The last line is
the daemon that starts after them and reads everything. "Live" is after a collection; "most RSS" is
the most the process had, looked at every 0.1 s (at the start: the system's own mark).

| | before | after |
| --- | --- | --- |
| 2,000 turns with 5 commands: live / most RSS | 20 / 91 MB | 19 / 83 MB |
| the daemon that starts after them: most RSS, time | 228 MB, 1.2 s | 71 MB, 0.6 s |
| 20,000 turns with 1 command: live / most RSS | 137 / 622 MB | 93 / 247 MB |
| the daemon that starts after them: most RSS, time | 1,365 MB, 8.8 s | 438 MB, 4.8 s |

CI's first run of its new step (2,000 turns, 40 at once, no commands) had 101 MB at most after 1,600 turns, and
66 MB in the daemon started after them.

"after" was measured before the words that the judge of auto mode keeps were bounded too, which
were 16 of the 93 MB.

What was in the 137 MB, by the heap profile: 80 the prompts and answers of finished turns, 16 a
second copy of the prompts (the judge's), 41 all else: about 2.5 kB for each turn with what the daemon starts with, of which the
record of the task without its texts is a third, its checkpoints a quarter, and the numbers and
places of its events the rest. The 622 MB were a save that writes the state file whole: it was
put together in memory first. The 1,365 MB were the events of all conversations, read at once.

    go test -tags load -run 'TestDay$' -v ./test/load/turns -load.day 2000 -load.day.at 4 \
      -load.day.input 1000 -load.day.chunks 250 -load.day.calls 5 -load.profiles FOLDER

The new tests on `dev` before the change: "after many turns: the store holds 80 MB" (now under 40,
16 of them the texts used last), and "1009890 bytes of what people wrote are kept".

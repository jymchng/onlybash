# The terminal after #911 (card #528)

`before` is v0.8.213 (decb711f6), the last one without #911. `no #971` is today's program without the repair of #971, which ends the work for a transcript that
was closed. `dev` is of 31 December, after v0.8.218. `new` is with #1028. All on GitHub's `ubuntu-latest`, the versions in turn, a conversation of 5,000 messages,
medians. The scripts are in `test/memday` (build tag `memday`; `SCREEN_VERSIONS` and `SCREEN_BUILD` name the versions).

## /resume and /search, alone and right after a transcript that was closed while it loaded

Ten runs each, `before` four. Processor time and bytes are of the client. (`TestSheetsAfterTranscript`)

| | | there after | slowest | processor time | allocated |
| --- | --- | --- | --- | --- | --- |
| /resume alone | before | 17 ms | 19 ms | 10 ms | 3 MB |
| | dev | 17 ms | 17 ms | 10 ms | 3 MB |
| /resume after a closed transcript | before | 16 ms | 17 ms | 125 ms | 35 MB |
| | no #971 | 15 ms | 18 ms | 1315 ms | 469 MB |
| | dev | 17 ms | 18 ms | 15 ms | 3 MB |
| /search alone | before | 16 ms | 16 ms | 360 ms | 163 MB |
| | dev | 17 ms | 18 ms | 370 ms | 163 MB |
| /search after a closed transcript | before | 17 ms | 33 ms | 250 ms | 71 MB |
| | no #971 | 33 ms | 34 ms | 1290 ms | 475 MB |
| | dev | 32 ms | 33 ms | 20 ms | 9 MB |

So yes, something still drew that nobody looked at: more than a second of processor time for each closed transcript. Where the processor is free that costs the
next list nothing; on a busy machine it did (0.3 s instead of 0.1 s, and once 1.1 s). Since #971 it stops.

## Memory, and when the whole transcript is there

Six runs each. (`TestTranscriptPeak`)

| | before | dev | new |
| --- | --- | --- | --- |
| most alive, opened once | 43.8 MB | 56.5 MB | 47.3 MB |
| most alive, opened 10 times | 48.1 MB | 59.9 MB | 51.1 MB |
| with garbage, opened 10 times | 85.8 MB | 105.4 MB | 92.7 MB |
| most resident, opened 10 times | 126.1 MB | 166.9 MB | 152.1 MB |
| alive once it is closed | 2.4 MB | 2.4 MB | 2.4 MB |
| the whole transcript is there after ctrl+o | 937 ms | 956 ms | 929 ms |
| processor time for that | 1090 ms | 1180 ms | 1040 ms |

What came with #911 was each text kept twice, and a list of all lines that nobody read. It went when the transcript was closed, so nothing piled up. #1028 leaves
it out. What is alive is then 3 MB more than before #911, and the most resident 26 MB more: that is garbage between two collections. It is not looked into further.

## Typing under load

200 keys, 30 in a second, in a window of 120 by 40, and how long each took to be on the screen. Eight runs for each version, half of them beside two busy loops for each
processor. No key was lost or changed its place, in 19,200. (`TestTypingUnderLoad`)

| p95, the lowest and the highest of the runs | before | dev | new |
| --- | --- | --- | --- |
| at rest | 7 to 17 ms | 10 to 15 ms | 9 to 17 ms |
| while an answer streams | 16 to 16 ms | 16 to 17 ms | 16 to 17 ms |
| while twenty agents work | 15 to 16 ms | 15 to 16 ms | 15 to 16 ms |
| while /diff of 300 files opens | 15 to 16 ms | 15 to 16 ms | 15 to 16 ms |
| at rest, busy machine | 13 to 20 ms | 11 to 19 ms | 11 to 18 ms |
| while an answer streams, busy machine | 14 to 19 ms | 18 to 20 ms | 14 to 20 ms |
| while twenty agents work, busy machine | 15 to 25 ms | 15 to 17 ms | 15 to 22 ms |
| while /diff of 300 files opens, busy machine | 15 to 18 ms | 16 to 18 ms | 16 to 17 ms |
| the slowest key of all | 33 ms | 28 ms | 30 ms |

Every list: `TestTypedLettersKeepTheirOrder` types in each sheet there is and finds none that gives a key back later (the fault of #935).
`TestTypedLettersReachTheirField` (#1034) reads back 24 fields and found two that lost a letter.

## The panels

`TestPanelsLeaveNothingBehind` walks through question, plan and agents panel at 100x30, 60x20 and 130x30: plain, in German and for a screen reader. After each it compares the
screen with the same one drawn from nothing (ctrl+l). Some of its screens are here, `.ansi` with colours.

## The shell that waits

`ps` shows `/bin/sh -c : OnlyBash puts this terminal in order when it is killed`, one for each open terminal. `TestShellThatWaitsForAKill`: it is a child of the
person's program and not of the daemon, has none of the marks by which the daemon knows what an agent started (#939), knows nothing but `PATH`, and
is gone after ctrl+c, ctrl+z, `kill`, `kill -9` and a closed terminal.

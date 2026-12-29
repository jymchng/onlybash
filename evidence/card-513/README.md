# The terminal after a whole day (card #513)

A stand-in model, no network. The machine was busy with other work (load 15 to 25 on
its few cores), so the times say little below 200 ms; bytes and processor time do.
"Before" is dev of 28 December 2026, v0.8.208 and later.

A turn is ten messages: a command with 400 lines, a new file, an edit, a picture, and
an answer with a table (`test/memday/screen_test.go`). The window is 120 by 40.

| At 5,000 messages | Before | After |
| --- | --- | --- |
| memory: heap, resident | 6.9 MB, 43 MB | 7.0 MB, 40 MB |
| at rest, processor time a minute | 100 ms | 100 ms |
| a key | 181 bytes | 143 bytes |
| page up | 3048 bytes | 1153 bytes |
| detailed transcript, first drawn | 1.9 s | 1.0 s |
| in it, the slowest of ten page ups | 1.8 s | 0.8 s |
| in it, processor time of those ten | 1.48 s | 0.23 s |
| an answer of 100 words | 46,198 bytes | 14,929 bytes |

`day-before.txt` and `day-after.txt` have all numbers, new, at 1,000 and at 5,000 messages.
Memory does not grow without end: 1.3 MB of heap when new, 2.7 at 1,000 messages, 7.0 at 5,000.

Not everything is faster: `/resume` took 1.1 s after and 0.1 s before, and `/search` 0.6 s and 0.1 s. Each was measured
once. They come right after the transcript, which may still have been read and drawn aside; that was not looked into.
For the same reason the numbers of the transcript do not say when all of it was there, only that keys waited less.
The highest resident memory was 69 MB, and 44 MB before.

**A slow line** (`slow-line.txt`): ssh in a container through `line.py`, which lets 10 KB/s
through and holds each byte for 200 ms. This machine's kernel has no `netem`, so `tc`
could not do it.

| | Before | After |
| --- | --- | --- |
| a key | 181 bytes | 143 bytes |
| page up | 2721 bytes, 0.69 s | 895 bytes, 0.40 s |
| the wheel | 2775 bytes, 0.68 s | 552 bytes, 0.40 s |
| an answer of 100 words in 10 s | 46,259 bytes | 13,841 bytes |

**At rest**, processor time in a minute (after): alone 80 ms, with a background shell
140 ms, with 50 sessions 160 ms, and 290 ms with the agents' screen open on them. Not one byte is drawn.

**Other files**: `screen-and-ssh.txt` has GNU screen and ssh at 100 and 60 columns, each compared
with the screen drawn anew by ctrl+l, and a line that was cut in the middle of an answer.
`suspend-kill-paste.txt` has ctrl+z, `fg`, `kill -9` and a paste of 5.5 MB at both widths. The
other terminals are in `test/e2e/odd_terminal_test.go`.

    go test -tags memday -run 'TestTerminalOfADay|TestTerminalAtRest' -v -timeout 90m ./test/memday

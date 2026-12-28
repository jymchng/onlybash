# The daemon forgets the requests of former turns (card #471)

`MEMDAY_TURNS=200 MEMDAY_SESSIONS=20 MEMDAY_IDLE_SECONDS=15 go test -tags memday -run TestMemoryOfADay -v ./test/memday`:
the real program on pseudo-terminals, a stand-in model, each turn with a command that prints 229 KB.
`before.txt` and `after.txt` are what it printed, of the 20 clients two.

| The daemon | Heap before | after | Memory (RSS) before | after |
| --- | --- | --- | --- | --- |
| just started | 1.1 MB | 1.1 MB | 28 MB | 28 MB |
| 50 turns | 10.9 MB | 2.3 MB | 61 MB | 40 MB |
| 100 turns | 20.7 MB | 2.8 MB | 77 MB | 42 MB |
| 200 turns | 39.4 MB | 4.0 MB | 186 MB | 50 MB |
| and 19 more conversations, 5 turns each | 58.7 MB | 10.6 MB | 154 MB | 61 MB |

Each turn's last request, with all its messages and tools, stayed until the provider's cache
forgets it (5 minutes, or an hour), also when a later turn had taken its place: the timer that
removes it held it. The heap profile showed the tools of every former turn.

The 200 turns took about three minutes, so none of those timers had run out: that is an hour's
worth of turns pressed together, not an hour. What still grows, about 12 KB a turn, are
the events of the conversation. The terminal's goroutines (up to 339) are connections that
Go keeps for 90 seconds; their number does not go on growing, and an idle terminal has 19 to 21.

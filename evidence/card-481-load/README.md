# Many conversations at once (card #481)

Raw output of `test/load/turns` on 28 December 2026, linux/amd64, 4 shared processors with a load
of 15 to 22 (named in the files), `GOMAXPROCS=2` for the daemon, no real model. "dev" is the
branch before the changes, "all" has #743, #752, #761 and #781 together, "-start" only #752 and
"-pg" only #781.

- `state-file.txt`: 1, 50 and 1,000 conversations, the per-user store. The two at 1,000 are
  equal within what the machine varies, but for processor time and allocations.
- `postgres.txt`: 100 conversations, PostgreSQL 16 in a container on the same machine, with the
  statements it was asked. With 300 the
  test after the change took 294 s, and one of 300 requests to start a turn ended with
  "connection reset by peer"; before the change it did not end within the ten minutes that a job
  may take here. 1,000 did not end within them after the change; before, it was not tried.
- `start-of-a-turn.txt`: 100 conversations, four pairs, #752 alone.
- `api.txt`: requests to an otherwise idle daemon with 1,000 conversations of 100 events each
  (`test/load`, times in ms).
- `fair-*.txt`: 8 conversations alone, and beside one with 60 subagents that write all the time.
- `day-before.txt`, `day-after.txt`: thousands of turns one after the other, 64 at once. "Written"
  is to files and connections. Before: ten parts of 1,000 turns, ended by the limit after 7,000.

    go test -tags load -run TestTurns -v ./test/load/turns -load.turns 1,100 -load.http 2 -load.tool false -load.watch
    go test -tags load -run TestFair -v ./test/load/turns -load.crowd 60
    go test -tags load -run TestDay -v ./test/load/turns -load.day 5000

With `-load.db URL` they use a PostgreSQL database, which they fill.

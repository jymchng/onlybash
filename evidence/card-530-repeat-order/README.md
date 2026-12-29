# Card #530: the order of the repeats, and a server that stops during an outage

All on GitHub's Linux runners with PostgreSQL 16, tests with `-race`.

## Two servers repeat what a copy lacks

A wrote a conversation (bypass) with a running turn; B then set it to manual, cancelled
the turn and deleted another conversation. The copy has none of it.

| | before (v0.8.217) | after |
|---|---|---|
| A sees the copy first | as B left it | as B left it |
| B sees it first | `bypass, RUNNING, the deleted one is back` | as B left it, some 0.25 s after A came |
| A is gone; the copy's record is set to manual; then B comes with its old change to bypass | `bypass` | `manual` stays |

`TestTheLastChangeCountsWhoeverRepeatsFirstPostgres`, `TestAnOldChangeDoesNotReplaceANewOnePostgres`.

## SIGTERM while the database is away

`stop.py PROGRAM`: the built `onlybash server`, a stand-in for the model, PostgreSQL in
Docker; "refuses" is `docker stop`, "silent" is `docker pause`.

| database | what runs | before | after |
|---|---|---|---|
| refuses | nothing | 0.0 s | 0.0 s |
| refuses | a turn waits for the model | 10.0 s | 2.0 s |
| refuses | a turn that has ended waits to be stored | 15.0 s | 2.1 s |
| refuses | the same, SIGTERM twice | 15.0 s | 2.0 s |
| silent | nothing | 0.0 s | 0.0 s |
| silent | a turn waits for the model | 10.0 s | 8.0 s |
| silent | a turn that has ended waits to be stored | still runs after 60 s | 8.0 s |
| silent | the same, SIGTERM twice | still runs after 60 s | 8.0 s |

Why it hung: when a call's context ends, lib/pq asks the server to cancel the statement and
goes on reading the answer. A server that is silent never sends one, so no time limit
counted. `TestTheServerStopsWhileTheDatabaseIsAwayPostgres` has both kinds, and that
another server then ends the turn.

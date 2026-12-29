# Long outages, two servers (card #530)

Tests in `internal/server`, 29 December 2026, PostgreSQL 16 in throwaway databases on GitHub's
runners, no real model. Each server reaches the database through a line of its own that the test cuts. A
lease is 0.3 s long in them instead of 30, so 5 minutes are 3 seconds. Nothing of this is visible in a terminal
but the text of a failed turn, so there are no captures.

| | before | after |
| --- | --- | --- |
| both servers without the database for 15 minutes, the model's answers come meanwhile | both turns RUNNING for ever | both COMPLETED with their answer, one question to the model each, one end each |
| one server's network cut for 2 minutes | goes on | goes on |
| one server's network cut for 7 minutes and more | RUNNING for ever, and the server that comes back goes on with it | FAILED with the reason, by the other server; the one that comes back stops it and stores nothing more |

"before" is `dev` with its limit of 5 minutes shortened alike (3 s):

    abandoned_test.go:168: server 0: RUNNING "" "" after 1 questions to the model
    abandoned_test.go:172: server 0: the turn ended 0 times
    abandoned_test.go:212: while the server is away: RUNNING ""
    abandoned_test.go:218: the server that is back still runs the turn

What the person reads: "The OnlyBash server that ran this turn stopped, or did not reach the database for
5 minutes. This turn was interrupted and is not started again by itself; the conversation is kept, so send a message to go on."

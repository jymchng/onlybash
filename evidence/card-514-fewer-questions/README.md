# Card #514: many conversations at once on PostgreSQL

## Where the minute went

Card #500 measured 79 to 99 s until a turn started, at 300 conversations, on a
machine that ten agents share. The load now also says whether the daemon got the
processor when it needed it (`processor_test.go`, from the kernel's own count).
On that machine, 100 conversations, load 21:

    processor in 51 s: the daemon ran 5.3 s and waited 81.8 s for its turn, 3.6 ms each time

So that minute was mostly other programs. The table below comes from a machine of
its own: GitHub's runner with 4 processors, which the daemon, PostgreSQL 16, the
stand-in model, the clients and the counting way to the database share. There
the old build starts 95 of 100 turns within 2.6 s at 300 conversations.

What did not depend on the machine was the count: 40 statements and 80 round trips
for each turn. A driver that prepares every statement goes there and back twice.
A turn waits for each of them in line, so their number is what a slow or distant
database multiplies.

An attempt that was wrong: with the two urgent connections also used for taking
and releasing leases, turns queued there (20 of 100 at any moment). They are for
renewals and stops only.

## Before and after

"before" is dev (decb711f6) with the same load program, "after" this card, both of
its pull requests. Runs in turns, as numbered. 3 rounds, 40 pieces of text over
2 s for each answer, one watching client for each turn. "start" runs from the
prompt to the model being asked and contains the waits of refused prompts.

A run fails when any turn is not complete. At 1,000 conversations, and with the
slow database, the old build failed because pieces of the streamed text were
missing from the stored events: more than 4,096 waited, and then pieces are left
out by design. The answers themselves were complete. With the database gone for
30 s it is worse: turns stayed RUNNING for ever and spending was lost.

## 100 conversations

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| before-1 | 39.4 | 244.7 / 586.0 ms | 23.7 / 84.9 ms | 81.8 | 0 | 14.43 ms | COMPLETED 401 | yes |
| after-2 | 41.6 | 138.2 / 466.6 ms | 10.0 / 44.2 ms | 26.0 | 0 | 13.10 ms | COMPLETED 401 | yes |
| after-3 | 41.6 | 151.5 / 481.4 ms | 11.3 / 46.2 ms | 25.9 | 0 | 13.30 ms | COMPLETED 401 | yes |
| before-4 | 38.9 | 307.3 / 613.6 ms | 27.8 / 75.6 ms | 81.6 | 0 | 14.95 ms | COMPLETED 401 | yes |
| before-5 | 38.9 | 265.4 / 608.1 ms | 34.1 / 76.7 ms | 82.1 | 0 | 15.11 ms | COMPLETED 401 | yes |
| after-6 | 41.6 | 129.4 / 475.6 ms | 21.3 / 46.2 ms | 25.9 | 0 | 13.51 ms | COMPLETED 401 | yes |

## 300 conversations

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| before-1 | 76.0 | 1096.2 / 2327.2 ms | 116.6 / 366.6 ms | 68.3 | 0 | 14.97 ms | COMPLETED 1201 | yes |
| after-2 | 85.6 | 631.1 / 2019.5 ms | 52.3 / 318.8 ms | 24.3 | 0 | 14.99 ms | COMPLETED 1201 | yes |
| after-3 | 86.5 | 580.7 / 1996.1 ms | 46.0 / 297.3 ms | 24.5 | 0 | 15.20 ms | COMPLETED 1201 | yes |
| before-4 | 73.2 | 1187.5 / 2389.0 ms | 151.7 / 337.0 ms | 69.2 | 0 | 16.97 ms | COMPLETED 1201 | yes |
| before-5 | 74.3 | 1088.2 / 2552.5 ms | 113.4 / 336.1 ms | 69.9 | 0 | 16.37 ms | COMPLETED 1201 | yes |
| after-6 | 87.4 | 530.3 / 1968.5 ms | 52.7 / 256.8 ms | 24.5 | 0 | 14.50 ms | COMPLETED 1201 | yes |

## 1,000 conversations

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| before-1 | failed: 969 of 1000 conversations | | | | | | COMPLETED 1063 | yes |
| after-2 | 74.6 | 6287.1 / 14092.6 ms | 772.4 / 2224.8 ms | 23.5 | 793 | 25.21 ms | COMPLETED 4001 | yes |
| after-3 | 75.0 | 6318.9 / 13942.1 ms | 808.5 / 2227.8 ms | 23.4 | 733 | 25.74 ms | COMPLETED 4001 | yes |
| before-4 | failed: 854 of 1000 conversations | | | | | | COMPLETED 1293 | yes |
| before-5 | failed: 899 of 1000 conversations | | | | | | COMPLETED 1203 | yes |
| after-6 | 73.4 | 6061.6 / 14645.8 ms | 757.1 / 2205.2 ms | 23.5 | 560 | 26.44 ms | COMPLETED 4001 | yes |

## 300, a database 20 ms away

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| before-1 | failed: 145 of 300 conversations | | | | | | COMPLETED 764 | yes |
| after-2 | 23.9 | 5837.1 / 10294.3 ms | 779.5 / 2440.5 ms | 23.7 | 155 | 17.71 ms | COMPLETED 1201 | yes |
| after-3 | 24.3 | 5957.0 / 10214.8 ms | 721.7 / 2415.7 ms | 23.8 | 98 | 18.24 ms | COMPLETED 1201 | yes |
| before-4 | failed: 172 of 300 conversations | | | | | | COMPLETED 557 | yes |
| before-5 | failed: 115 of 300 conversations | | | | | | COMPLETED 671 | yes |
| after-6 | 24.1 | 5880.8 / 10315.3 ms | 755.8 / 2247.4 ms | 23.8 | 98 | 18.07 ms | COMPLETED 1201 | yes |

## 300, the database gone for 30 s (5 rounds)

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| after-1 | 30.6 | 656.9 / 2750.6 ms | 132.8 / 30238.5 ms | 22.4 | 2583 | 22.57 ms | COMPLETED 1801 | yes |
| before-2 | failed: 287 of 300 conversations | | | | | | COMPLETED 80, RUNNING 287 | 6600 of 8000 |
| after-3 | 30.0 | 749.9 / 31722.2 ms | 130.2 / 29733.2 ms | 22.4 | 2894 | 23.18 ms | COMPLETED 1801 | yes |

## 300, 32 connections

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| before-1 | 77.4 | 935.5 / 2124.9 ms | 106.3 / 331.9 ms | 69.4 | 0 | 14.29 ms | COMPLETED 1201 | yes |
| after-2 | 87.2 | 480.4 / 2020.1 ms | 71.5 / 217.8 ms | 23.9 | 0 | 14.55 ms | COMPLETED 1201 | yes |
| after-3 | 89.8 | 444.7 / 1956.4 ms | 45.9 / 193.9 ms | 24.0 | 0 | 14.40 ms | COMPLETED 1201 | yes |
| before-4 | 74.9 | 810.8 / 2517.4 ms | 181.3 / 324.5 ms | 68.9 | 0 | 16.12 ms | COMPLETED 1201 | yes |
| before-5 | 74.9 | 923.4 / 2514.9 ms | 157.1 / 416.8 ms | 69.6 | 0 | 15.72 ms | COMPLETED 1201 | yes |
| after-6 | 90.7 | 410.5 / 1944.8 ms | 50.3 / 170.8 ms | 24.0 | 0 | 13.74 ms | COMPLETED 1201 | yes |

## 300, 20 ms away, 48 connections

| run | turns/s | start p50 / p95 | end told p50 / p95 | round trips per turn | sent again | processor per turn | tasks | spent = turns |
|---|---|---|---|---|---|---|---|---|
| after-1 | 59.2 | 1467.1 / 3675.5 ms | 259.5 / 546.0 ms | 22.2 | 0 | 21.64 ms | COMPLETED 1201 | yes |
| before-2 | failed: 233 of 300 conversations | | | | | | COMPLETED 435 | yes |
| after-3 | 59.2 | 1389.8 / 3831.6 ms | 248.2 / 570.6 ms | 22.3 | 0 | 22.60 ms | COMPLETED 1201 | yes |

`psql` after each run: no prompt has two tasks, no task has two `task.started` or
`task.completed`. The last column compares the spending table with the tokens in
the stored ends of the turns.

32 connections instead of 16 change nothing while the database is near. With one
20 ms away, 48 instead of 16 give 59 turns/s instead of 24.

## Tests

`TestLostAnswersSaveNothingTwice` failed first: `database/sql` itself repeats a
statement whose connection broke, also when it had been carried out:

    INSERT INTO tasks: task tsk already exists: conflict: version mismatch or duplicate
    UPDATE tasks SET lease_owner: tasks tsk: conflict: version mismatch or duplicate
    INSERT INTO events: ... duplicate key value violates unique constraint "events_pkey"

`TestTurnAsksTheStoreLittle` failed first with 17 questions for a turn; now 11.
CI also runs 50 conversations and fails above 32 round trips for each turn.

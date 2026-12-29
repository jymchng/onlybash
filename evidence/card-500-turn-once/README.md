# Starting turns with PostgreSQL (card #500)

`test/load/turns` as of card #481, on 28 and 29 December 2026: linux/amd64, 4 processors shared with other
work (the machine's load is in each block), `GOMAXPROCS=2`, no real model, PostgreSQL 16 in a container on
the same machine. "base" is v0.8.206 with 4 connections, "once" is this change with 4, "poolN" with N
("waits" are statements that waited for a free connection, and the sum of their waiting).
One run of each: with a load that changes this much, differences below a third mean little.

- processor time for a turn, 100 conversations: 37.7 ms before, 19.1 to 22.1 ms after
  (not measured apart: taken to be from looking up the program behind a connection once, which v0.8.207
  has by another change, so this branch adds nothing to it any more)
- 300 conversations: "base" passed, with starts at p95 79 s. With this change and 4 connections it failed
  three times. In one the reason is known: this change's first form refused a new turn after 20 s, and the
  load program does not send it again. For the other two the test's own message was cut off; in the last of
  them, which no longer had that refusal, the daemon's log ends with task leases that it could not renew in
  time. With 16 connections it passed, once, with starts at p95 99 s and a higher machine load: the slow
  tail of the starts is not gone.
- 32 connections were not better than 16.
- not run: 1,000 conversations, and a database over a slow network

## m1

```
load: 19.68 19.80 20
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 20s
  events at watching clients: 5389, p50 / p95 / p99 / max 617.1 / 1508.8 / 2094.6 / 3794.8 ms
  longest time without progress of any turn: 19s
| base100 | 2 | no | 100 | 3.2 | 6500.0 / 27317.1 ms | 716.0 / 1409.7 ms | 1975.2 / 3783.2 ms | 8909.2 / 30395.2 / 35817.2 ms | 37.72 ms | 0.00 ms | 29370 (4011 kB) | 42.63 ms | 110 | 0 | 72.2 MB | 288 kB | 14 | 701 / 120 | 300 / 115 | 1.5 MB / 4.6 MB |
--- PASS: TestTurns (139.12s)
3820 | 408 | 3820 | SELECT data FROM tasks WHERE id=$1
3465 | 584 | 7221 | SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::
1504 | 18 | 1504 | SELECT data FROM sessions WHERE id=$1
903 | 217 | 2002 | SELECT data FROM tasks WHERE ($1::text = $13 OR agent_id = $1::text) AND ($2::text = $14 O
903 | 222 | 903 | UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4, lease_expiry=$5, updat
802 | 775 | 802 | UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5,
802 | 193 | 802 | SELECT data FROM agents WHERE id=$1
401 | 140 | 401 | INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, creat
401 | 211 | 401 | WITH per_session AS (INSERT INTO spending_sessions AS o SELECT $1::text,$2::text,$3::text,
401 | 118 | 401 | UPDATE tasks SET lease_owner=$3, lease_expiry=$4 WHERE id=$1 AND lease_owner=$2
401 | 103 | 401 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
401 | 119 | 401 | INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5
all statements | 16632 | 4174
load: 23.53 21.49 20
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 57s
  events at watching clients: 15576, p50 / p95 / p99 / max 992.8 / 5119.8 / 7792.8 / 22404.8 ms
  longest time without progress of any turn: 49s
| base300 | 2 | no | 300 | 3.2 | 7692.0 / 78904.0 ms | 1115.5 / 5288.0 ms | 2815.2 / 8295.2 ms | 9880.7 / 84795.2 / 87999.2 ms | 39.82 ms | 0.00 ms | 30783 (4724 kB) | 27.16 ms | 113 | 0 | 151.8 MB | 99 kB | 17 | 1794 / 321 | 901 / 316 | 1.6 MB / 6.3 MB |
--- PASS: TestTurns (399.61s)
14213 | 2630 | 14213 | SELECT data FROM tasks WHERE id=$1
10427 | 1424 | 23905 | SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::
4595 | 629 | 4595 | SELECT data FROM sessions WHERE id=$1
2801 | 1230 | 2801 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
2703 | 811 | 2703 | UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4, lease_expiry=$5, updat
2703 | 607 | 6002 | SELECT data FROM tasks WHERE ($1::text = $13 OR agent_id = $1::text) AND ($2::text = $14 O
2402 | 1293 | 2402 | UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5,
2402 | 313 | 2402 | SELECT data FROM agents WHERE id=$1
1201 | 1110 | 1201 | INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, creat
1201 | 203 | 1201 | INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5
1201 | 408 | 1201 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
1199 | 618 | 1199 | UPDATE tasks SET lease_owner=$3, lease_expiry=$4 WHERE id=$1 AND lease_owner=$2
all statements | 52667 | 15298
```

## m2

```
load: 19.74 20.65 21
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 13s
  events at watching clients: 5799, p50 / p95 / p99 / max 301.4 / 902.3 / 1400.1 / 4124.8 ms
  longest time without progress of any turn: 2s
| once100 | 2 | no | 100 | 5.4 | 3180.0 / 23188.7 ms | 408.0 / 1024.0 ms | 975.2 / 2085.4 ms | 4288.8 / 24115.8 / 24611.4 ms | 19.08 ms | 0.00 ms | 16431 (2519 kB) | 15.62 ms | 107 | 0 | 85.5 MB | 286 kB | 14 | 703 / 120 | 293 / 115 | 1.6 MB / 6.9 MB |
--- PASS: TestTurns (80.93s)
3495 | 454 | 3495 | SELECT data FROM tasks WHERE id=$1
3163 | 625 | 7547 | SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::
1503 | 296 | 1503 | SELECT data FROM sessions WHERE id=$1
903 | 274 | 2002 | SELECT data FROM tasks WHERE ($1::text = $13 OR agent_id = $1::text) AND ($2::text = $14 O
903 | 225 | 903 | UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4, lease_expiry=$5, updat
802 | 5 | 802 | SELECT data FROM agents WHERE id=$1
802 | 146 | 802 | UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5,
401 | 271 | 401 | WITH per_session AS (INSERT INTO spending_sessions AS o SELECT $1::text,$2::text,$3::text,
401 | 118 | 401 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
401 | 185 | 401 | INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5
401 | 96 | 401 | INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, creat
401 | 271 | 401 | UPDATE tasks SET lease_owner=$3, lease_expiry=$4 WHERE id=$1 AND lease_owner=$2
all statements | 15777 | 3772
load: 18.46 19.82 21
--- FAIL: TestTurns (167.62s)
FAIL
7782 | 1459 | 7782 | SELECT data FROM tasks WHERE id=$1
6059 | 1439 | 15615 | SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::
2769 | 392 | 2769 | SELECT data FROM sessions WHERE id=$1
1732 | 598 | 1732 | UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4, lease_expiry=$5, updat
1732 | 317 | 2966 | SELECT data FROM tasks WHERE ($1::text = $13 OR agent_id = $1::text) AND ($2::text = $14 O
1537 | 458 | 1537 | SELECT data FROM agents WHERE id=$1
1484 | 658 | 1484 | UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5,
1067 | 303 | 1067 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
742 | 280 | 742 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
742 | 133 | 742 | INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, creat
742 | 108 | 742 | INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5
742 | 209 | 742 | UPDATE tasks SET lease_owner=$3, lease_expiry=$4 WHERE id=$1 AND lease_owner=$2
all statements | 31294 | 8393
```

## m3

```
load: 24.16 22.59 21
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
    turns_test.go:537: 13 of 300 sessions failed
  longest time without progress of any turn: 37s
--- FAIL: TestTurns (177.40s)
FAIL
9226 | 1324 | 9226 | SELECT data FROM tasks WHERE id=$1
7085 | 1235 | 18411 | SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::
3233 | 591 | 3233 | SELECT data FROM sessions WHERE id=$1
2012 | 607 | 3446 | SELECT data FROM tasks WHERE ($1::text = $13 OR agent_id = $1::text) AND ($2::text = $14 O
2012 | 932 | 2012 | UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4, lease_expiry=$5, updat
1737 | 97 | 1737 | SELECT data FROM agents WHERE id=$1
1724 | 587 | 1724 | UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5,
1381 | 216 | 1381 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
862 | 218 | 862 | UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval $4 WHERE
862 | 567 | 862 | INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, creat
862 | 579 | 862 | UPDATE tasks SET lease_owner=$3, lease_expiry=$4 WHERE id=$1 AND lease_owner=$2
862 | 201 | 862 | INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5
all statements | 36910 | 9339
```

## p100

```
load: 26.59 26.10 23
--- FAIL: TestTurns (308.42s)
FAIL
all statements | 55200 | 14643
POOL 4 open 4 waits 52417 waited 21h7m12.997343314s
POOL 4 open 4 waits 56559 waited 22h37m36.54281664s
load: 38.49 30.61 26
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 45s
  events at watching clients: 15081, p50 / p95 / p99 / max 713.8 / 6476.8 / 11212.8 / 38600.8 ms
  longest time without progress of any turn: 7s
| pool16-300 | 2 | no | 300 | 4.5 | 4088.0 / 99012.0 ms | 916.0 / 7600.0 ms | 2007.2 / 13607.2 ms | 6007.2 / 103387.5 / 106568.5 ms | 22.46 ms | 0.00 ms | 17033 (2923 kB) | 1002.42 ms | 110 | 0 | 136.8 MB | 288 kB | 20 | 2098 / 322 | 905 / 329 | 1.6 MB / 9.2 MB |
--- PASS: TestTurns (270.51s)
all statements | 51456 | 20896
POOL 16 open 16 waits 47087 waited 18h8m7.071396019s
POOL 16 open 16 waits 51826 waited 19h3m46.897519731s
```

## p1

```
load: 23.94 25.87 26
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 29s
  events at watching clients: 5095, p50 / p95 / p99 / max 596.8 / 1320.8 / 1701.8 / 2780.8 ms
  longest time without progress of any turn: 4s
| pool32-100 | 2 | no | 100 | 4.7 | 4616.0 / 31704.0 ms | 786.5 / 1503.5 ms | 1999.2 / 3007.0 ms | 7312.2 / 33884.7 / 34212.0 ms | 22.13 ms | 0.00 ms | 17211 (3017 kB) | 150.23 ms | 106 | 0 | 86.4 MB | 299 kB | 16 | 699 / 121 | 326 / 144 | 1.6 MB / 6.7 MB |
--- PASS: TestTurns (92.02s)
all statements | 15676 | 7991
POOL 32 open 32 waits 6852 waited 42m58.275663099s
POOL 32 open 32 waits 9461 waited 56m55.421827399s
load: 28.00 26.80 26
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 20s
  events at watching clients: 5253, p50 / p95 / p99 / max 404.8 / 1194.8 / 1406.8 / 3699.9 ms
  longest time without progress of any turn: 4s
| pool16-100 | 2 | no | 100 | 5.4 | 3576.0 / 26300.0 ms | 515.9 / 1499.1 ms | 1403.2 / 3087.2 ms | 4798.3 / 28778.0 / 30089.6 ms | 19.54 ms | 0.00 ms | 16607 (2681 kB) | 118.33 ms | 105 | 0 | 81.8 MB | 295 kB | 14 | 682 / 121 | 293 / 128 | 1.6 MB / 7.0 MB |
--- PASS: TestTurns (85.58s)
all statements | 15639 | 5881
POOL 16 open 16 waits 10453 waited 51m17.354287344s
POOL 16 open 16 waits 13552 waited 1h14m25.677957991s
load: 26.06 26.47 26
| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |
  longest time without progress of any turn: 16s
  events at watching clients: 5891, p50 / p95 / p99 / max 294.8 / 1100.8 / 2100.8 / 5091.8 ms
  longest time without progress of any turn: 5s
| pool4-100 | 2 | no | 100 | 5.1 | 3096.0 / 25696.0 ms | 400.0 / 2012.0 ms | 1115.2 / 2791.2 ms | 4102.2 / 27303.2 / 28919.2 ms | 20.57 ms | 0.00 ms | 16564 (2643 kB) | 174.62 ms | 109 | 0 | 70.2 MB | 303 kB | 18 | 687 / 121 | 284 / 116 | 1.6 MB / 7.0 MB |
--- PASS: TestTurns (92.01s)
all statements | 16091 | 4054
POOL 4 open 4 waits 10563 waited 1h10m5.30384806s
POOL 4 open 4 waits 14331 waited 1h39m11.398101663s
```

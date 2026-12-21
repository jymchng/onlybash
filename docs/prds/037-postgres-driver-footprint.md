# PRD-037: Postgres driver footprint

Status: proposed · Wave: 2 · Depends on: 036 (size report and budget) · Enables: —

Measured at the v0.8.133 dev tree, Go 1.27.4, linux/amd64, stripped build
(`-trimpath -ldflags="-s -w"`): 19,599,623 B, 332 packages, 59 modules.

## Problem

1. **pgx is the largest third-party component of the binary.**
   `go tool nm -size` attributed to `github.com/jackc/pgx/v5` and its
   packages 1,194,313 B of file-backed symbols: `pgtype` alone is 900,125 B
   (mostly generic array/range codec instantiations and
   `initDefaultMap`, 20,528 B), `pgconn` 136,604 B, `pgproto3` 79,659 B.
2. **It drags in two more modules for features the store never uses.**
   - `golang.org/x/text` (272,631 B) is reachable only through
     `pgx/v5/pgconn` → `x/text/secure/precis` (SCRAM password normalisation).
     It is linked a second time beside the copy the standard library vendors:
     70 symbols (97,434 B) exist at both `vendor/golang.org/x/text/...` and
     `golang.org/x/text/...` (e.g. `unicode/norm.decomps`, 19,650 B each).
   - `encoding/xml` (72,591 B) is reachable only through
     `pgx/v5/pgtype` (its XML codec).
   - `github.com/jackc/puddle/v2` (12,668 B), `pgpassfile`, `pgservicefile`.
3. **The cost is measurable end to end.** In a scratch copy of the tree with
   `postgres.go` and `workflow_postgres.go` build-tagged out (so pgx, x/text
   and encoding/xml leave the graph), the same stripped build is
   15,401,223 B: **4,198,400 B smaller (−21.4 %)**. The store's own
   `*Postgres` methods are only 61,124 B of symbols, so ≈4.1 MB of that is
   the driver graph and the metadata (pclntab, types) it pulls in.
4. **The Postgres store is optional at runtime but mandatory at link time.**
   It is opened only when `ONLYBASH_DB_URL` is set
   (`internal/server/server.go:98`), yet every user of the binary - every
   `--version`, every TUI launch - carries the driver.
5. **The dependency surface actually used is small.**
   `internal/store/postgres.go` uses `pgxpool.Pool.Begin/Close/Exec/Ping/Query/QueryRow`,
   `pgx.Tx` and `pgx.ErrNoRows`; `workflow_postgres.go` uses
   `Exec/Query/QueryRow` and a `SQLState() string` assertion for unique
   violations (23505). No `CopyFrom`, `Listen/Notify`, `Batch`, `hstore` or
   extensions.

## Goal

Keep every Postgres behaviour (same DSNs, schema, SQL, transactions,
pooling, auth methods, error mapping) while replacing the heavyweight
driver behind `store.OpenPostgres` with the smallest correct option, judged
by a spike with a hard gate, and remove pgx and everything only it needs
from `go.mod` if the gate passes.

## Non-goals

- Removing Postgres support, or making it a build tag: every shipped binary
  keeps it (the owner's instruction is to preserve all functionality).
- Changing the `store.Store` interface, the SQL schema, the queries or the
  JSON persisted in Postgres.
- Changing `ONLYBASH_DB_URL` / `ONLYBASH_TEST_DB_URL` semantics.
- Touching `internal/memory/lock_other.go` (it uses
  `github.com/rogpeppe/go-internal` on non-Linux; unrelated).
- Removing NATS or any other transport.

## Design

### 1. Keep the boundary, replace the engine

`OpenPostgres(ctx, dsn) (*Postgres, error)` keeps its signature (the server
assigns it to `store.Store`, `server.go:98`). `Postgres` holds
`*sql.DB` instead of `*pgxpool.Pool`. The mechanical mapping:

| Today | After |
| --- | --- |
| `pgxpool.ParseConfig(dsn)` + `NewWithConfig` | `sql.Open(driver, dsn)` + `PingContext` |
| `pool.Begin(ctx)` | `db.BeginTx(ctx, nil)` |
| `pgx.Tx` | `*sql.Tx` |
| `pool.QueryRow/Query/Exec` | identical names on `*sql.DB` / `*sql.Tx` |
| `pgx.Rows` | `*sql.Rows` |
| `pgconn.CommandTag.RowsAffected()` | `sql.Result.RowsAffected()` |
| `pgx.ErrNoRows` (`postgres.go:1009`) | `sql.ErrNoRows` |
| `interface{ SQLState() string }` (`workflow_postgres.go:12-16`) | the driver's unique-violation error (a small `isUniqueViolation` per driver) |

Placeholders are already `$1`-style, which both candidates support.
`db.SetMaxOpenConns(max(4, runtime.NumCPU()))` preserves pgxpool's default
pool bound; `SetMaxIdleConns` and `SetConnMaxLifetime` are set explicitly
rather than relying on `database/sql` defaults.

`internal/store/postgres_test.go` also imports `pgxpool` (line 12) to create
and drop the per-test schema (`:29-57`); it moves to `database/sql` with the
same DSN.

### 2. Candidates, decided by measurement

The spike branch builds each candidate and records size, test results and
benchmarks:

| Candidate | What it is | Expected effect |
| --- | --- | --- |
| A. `github.com/lib/pq` | Pure-Go `database/sql` driver | Removes pgx (1.19 MB), x/text (0.27 MB), encoding/xml (0.07 MB); adds the driver |
| B. Minimal driver on `pgx/v5/pgconn` | Keep the wire protocol and SCRAM, drop `pgtype`/`pgxpool`/`pgx` core | Removes ≈1.0 MB (pgtype + pgx core), keeps x/text |
| C. Status quo | pgx | 0 |

Candidate A is the primary design: it is the least code to own and the
driver is mature. Candidate B is the fallback if A's driver turns out to
cost more than ~1 MB or fails a compatibility test. Candidate C wins if
neither passes the gate.

The spike measures with `scripts/binary-size.sh` (036) on the same commit
and records the numbers in `evidence/`.

### 3. Compatibility matrix the gate must cover

- DSN forms: `postgres://user:pass@host:5432/db?sslmode=disable` and the
  keyword form `host=... user=... dbname=...`, plus the `search_path`
  parameter the tests append (`postgres_test.go:55`).
- Auth: SCRAM-SHA-256 (the common case), MD5, plain password, trust.
- TLS: `sslmode=disable`, `require`, `verify-full` with a CA.
- Types actually stored: `text`, `bigint`, `jsonb`, `timestamptz`, `bytea`,
  arrays of text in metadata, `NULL`.
- Transactions: `Begin`/`Commit`/`Rollback`, including a rollback on error.
- Concurrency: the store's compare-and-swap and idempotency claims under
  parallel tests (`-race`), and no leaked connections (`db.Stats().InUse == 0`
  after the suite).
- Unique violation mapping for workflow runs.
- Error strings: `OpenPostgres` wraps errors with `store: ...`; the tests
  assert behaviour, not pgx text.

### 4. What ships

If the gate passes with ≥2,000,000 B net reduction: the driver swap, the
`go.mod`/`go.sum` change, and the test update. `pgx` and `x/text` are removed
by `go mod tidy` only when nothing else imports them (`x/text` is used only
by pgconn today; `encoding/xml` only by pgtype). If the gate fails, the PRD
is closed with the measured numbers and the tree stays as it is.

## Alternatives

- **Keep pgx and vendor a trimmed pgtype.** The default type map is one
  function that references every codec; trimming means forking pgx and
  carrying it forever. Rejected: a fork is a larger maintenance cost than a
  driver swap.
- **Move Postgres to a helper binary or plugin.** Preserves functionality
  only across a two-binary deployment; the product is a single binary
  (`docs/ARCHITECTURE.md:53`). Rejected.
- **Build tag for a "lean" binary.** Removes functionality from the shipped
  artifact. Rejected.
- **Use pgx's `database/sql` adapter (`pgx/v5/stdlib`).** Keeps pgx linked;
  no size win.

## Compatibility

- Behavioural compatibility is the compatibility matrix above; the CLI, API
  and settings do not change.
- `ONLYBASH_DB_URL` DSNs that pgx accepted must keep working. Any DSN
  option the new driver cannot honour is documented in
  `docs/configuration.md` and called out in the PR before merge.
- Existing Postgres databases need no migration: the schema is created
  idempotently on open (`postgres.go:31-129`).

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- running the entire `internal/store` Postgres suite against a real server
  (`ONLYBASH_TEST_DB_URL`) on both drivers, with no new skips;
- running the same suite against `Memory` and comparing results (the tests
  already exercise both implementations with the same helpers);
- `go test -race ./...`, the e2e suite and the model gate;
- `testdata/inventory.golden` (036) unchanged - the Postgres store is not a
  provider, tool or route, but the golden proves nothing else moved;
- building all six release targets, since the chosen driver must be pure Go
  and cross-compile with `CGO_ENABLED=0`.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S37-1 | Full Postgres suite (agents, sessions, tasks, events, idempotency, CAS, purge, workflows) passes on the new driver | `internal/store/postgres_test.go` against a real server |
| S37-2 | DSN matrix: URL, keyword form, `search_path`, `sslmode=disable/require` | new `postgres_dsn_test.go` (skips without a server) |
| S37-3 | 100 goroutines doing Begin/Exec/Commit/Rollback under `-race`; `db.Stats().InUse == 0` at the end | new test |
| S37-4 | Unique violation on a workflow run still returns `ErrConflict` with the same wrapped message shape | `workflow_postgres_test.go` |
| S37-5 | The stripped linux/amd64 binary is ≥2,000,000 B smaller, recorded by `scripts/binary-size.sh --json` | `evidence/` |
| S37-6 | `go mod graph` contains no `jackc/pgx` or `golang.org/x/text` after the swap | CI |
| S37-7 | `go test -race ./...` and the e2e suite pass with the driver swapped | CI |
| S37-8 | Six release targets build with `CGO_ENABLED=0` | CI cross-compile |

## Acceptance

- Net stripped-binary reduction ≥ 2,000,000 B (target: ≤ 17,500,000 B from
  19,599,623 B), measured by 036's script on the same commit.
- Every Postgres test that runs on `dev` also runs after the swap (same
  skip reasons only: no `ONLYBASH_TEST_DB_URL`), and all pass.
- No behaviour change in the compatibility matrix; the DSN and error-wrapping
  docs are updated where they differ.
- `go test -race ./...`, e2e, model gate and the inventory golden pass.
- If no candidate reaches 2 MB, the PRD is closed as "not worth it" with the
  measured numbers in `evidence/` and no code change.

## Rollout

1. Spike on `feat/pg-driver-spike`: candidate A integrated behind
   `OpenPostgres`, suite against a real Postgres, size recorded.
2. If A passes, land it as one PR (driver, tests, docs); otherwise try B on
   the same branch and repeat.
3. Update `docs/configuration.md` only if a DSN capability changes; update
   this PRD's Implementation note with the final numbers either way.

## Implementation note (P152 wave 2, 2026-12-21)

Candidate A shipped: `database/sql` + `github.com/lib/pq`, pool bounded with
`SetMaxOpenConns(max(4, NumCPU))`. The stripped linux/amd64 binary went from
19,550,368 B to **16,257,184 B (-3,293,184 B, -16.8 %)**, 332 → 309 packages
and 59 → 54 modules, so both the 2,000,000 B gate and the 17,500,000 B target
passed. The full Postgres suite passes against a real server under `-race`,
along with the whole race suite, e2e and the model gate; the 036 inventory
goldens are unchanged. Evidence: `evidence/166-postgres-driver-swap.txt`.

One correction to the problem statement above: `golang.org/x/text` did not
leave the graph - `go mod why` shows bubbletea → go-localereader →
`x/text/transform`. Only pgx, puddle, pgpassfile and pgservicefile were
removed.

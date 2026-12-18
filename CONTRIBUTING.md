# Contributing to OnlyBash

Thanks for helping. This project is small enough to keep the rules short.

## Before you start

Read [AGENTS.md](AGENTS.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
The minimal-harness philosophy is a design constraint, not decoration: harness changes
that prescribe workflow will be rejected.

## Workflow

1. Branch from `dev`: `feat/<slug>`, `fix/<slug>` or `chore/<slug>`.
2. Keep commits focused and conventional (`feat:`, `fix:`, `docs:`, `test:`,
   `chore:`, `refactor:`). The release version is derived from them.
3. Run the gate before pushing (`make lint test e2e gate`; the `gate` target is
   the `/model` end-to-end gate, `scripts/model-gate.sh`):

   ```sh
   make lint test e2e gate
   ```

4. Open a pull request against `dev`, not `main`. Describe the behaviour change
   and its trade-off.
5. The maintainer runs `scripts/changelog-cut.sh` on `dev` (moving the
   *Unreleased* entries under the next version's heading), commits it, and
   merges `dev` → `main`. CI on `main` tags that version and publishes
   binaries, with the version's `CHANGELOG.md` section as the release notes.

## Performance

Benchmarks live beside the code (`*_bench_test.go`, `perf_bench*_test.go`).
Run them with:

```sh
go test -run '^$' -bench . -benchmem ./internal/tui ./internal/store ./internal/runtime ./internal/model ./internal/api
```

`TestPerformanceBudget*` tests run in the normal `go test ./...` (skipped
with `-short`) and fail on order-of-magnitude regressions; see
`docs/OPERATIONS.md` ("Performance budgets"). A change that makes one fail
needs a reason, not a looser bound.

## Code standards

* Go 1.26; `gofmt` and `go vet` are non-negotiable.
* Every exported symbol has a doc comment.
* Errors wrap with `%w`; sentinel errors live beside their interface.
* Accept `context.Context` first; never store one in a struct.
* Tests are table-driven where natural and never require network access.
* New dependencies need a reason in the PR description.

## Documentation changes

Public API changes update `docs/api.md`; wire-format changes update
`docs/protocol.md`; user-visible changes update `CHANGELOG.md` under
*Unreleased*.

## Security

Please report vulnerabilities privately per [SECURITY.md](SECURITY.md), not in a
public issue.

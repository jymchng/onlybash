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
3. Run the gate before pushing (the `gate` target is the `/model` end-to-end
   gate, `scripts/model-gate.sh`):

   ```sh
   make lint test e2e gate
   ```

4. Open a pull request against `dev`, not `main`. Describe the behaviour change
   and its trade-off. One change for each pull request, so that it can go in alone.
5. It is merged when `Verify` is green. `dev` goes to `main` as a release after
   about four changes or two hours, fixes for safety at once: see
   [BRANCHING.md](docs/BRANCHING.md).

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

## Fuzz tests

What draws (Markdown, wrapping, the selection, typing, keys in pieces) and
what reads from outside (the transcript file, settings, the streams of the
providers and of the daemon) has fuzz tests in `*_fuzz*_test.go`. Their seeds
run with the normal tests. To look for new input, one at a time:

```sh
nice go test ./internal/tui -run '^$' -fuzz '^FuzzLayout$' -fuzztime 5m -parallel 2
```

An input that fails is written to `testdata/fuzz`: fix the cause and make the
input a seed (`f.Add`) or a test with a name.

## Code standards

* Go 1.26; `gofmt` and `go vet` are non-negotiable.
* Every exported symbol has a doc comment.
* Errors wrap with `%w`; sentinel errors live beside their interface.
* Accept `context.Context` first; never store one in a struct.
* Tests are table-driven where natural and never require network access.
* New dependencies need a reason in the PR description.

## Documentation changes

The pull request that changes something also changes the documents that describe
it. Search them for the old behaviour. The HTTP API is in `docs/api.md`, the wire
format in `docs/protocol.md`, commands and flags in `docs/reference.md`, settings in
`docs/configuration.md`. What a user sees gets an entry in `CHANGELOG.md` under
*Unreleased*. `docs/env-vars.md` is generated: change `internal/envvar`, then run
`UPDATE_DOCS=1 go test ./internal/envvar -run TestEnvDocs`.

## Security

Please report vulnerabilities privately per [SECURITY.md](SECURITY.md), not in a
public issue.

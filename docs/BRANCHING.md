# Branching, CI and release

## Branches

| Branch | Purpose | Protected |
| --- | --- | --- |
| `main` | Released code. Only receives merges from `dev`. | yes |
| `dev` | Integration branch. All work lands here first. | yes |
| `feat/<slug>`, `fix/<slug>`, `chore/<slug>` | Short-lived work branches, one per change or agent worktree. | no |

## Flow

```
feat/x ──┐
feat/y ──┼──▶ dev ──▶ main ──(tag vA.B.C)──▶ release workflow
feat/z ──┘
```

1. Each agent works in its own worktree on a `feat/*` branch and commits
   regularly (small, focused commits with a conventional prefix:
   `feat:`, `fix:`, `docs:`, `test:`, `chore:`).
2. When an agent finishes, it pushes its branch and reports. The orchestrator
   merges it into `dev` (squash or merge commit, review-first).
3. `dev` must be green: `go build ./...`, `go vet ./...`, `go test -race ./...`.
4. The orchestrator opens/merges `dev` → `main`. Full CI runs on `main`.
5. When CI on `main` passes, CI computes the next semantic version from the
   commits since the last tag and pushes `vA.B.C`.
6. The tag triggers the release workflow: cross-compiled binaries, checksums and
   a GitHub release.

## Versioning

Versioning is derived automatically from the commits since the last tag.

**The project is pre-1.0 and every release is a patch bump**, whatever the
commit types — `v0.8.2` → `v0.8.3` → `v0.8.4`. This keeps the minor stable while
the API is still settling.

The one exception is an explicit `BREAKING CHANGE:` footer, which bumps the
major (`v0.8.4` → `v1.0.0`) so a genuine break is never shipped silently as a
patch. A `!` after the type (e.g. `feat!:`) is not treated as breaking; write
the `BREAKING CHANGE:` footer explicitly when you mean it.

## CI

`.github/workflows/ci.yml` runs on pushes to `dev`/`main` and on pull requests.
Three jobs run at the same time: the checks with the benchmarks and e2e tests,
the tests with `-race` and Postgres, and the cross-compile of the release
targets. The `Verify` job then fails unless all three succeeded; wait for that
one before merging. The release job on `main` waits for it too. A new part goes
into the `needs` of `verify`. Together they check:

* `gofmt -l` must be empty.
* `go vet ./...`.
* `go build ./...`.
* `go test -race -count=1 ./...`.
* `go test -tags e2e -count=1 ./test/e2e/...` (fake provider; no network).

`.github/workflows/release.yml` runs on `v*` tags:

* Builds linux/darwin/windows for amd64 and arm64.
* Emits `onlybash_<version>_<os>_<arch>.tar.gz` / `.zip` plus `checksums.txt`.
* Creates the GitHub release with generated notes.

## Local gate before pushing

```sh
make lint test e2e gate
```

`make gate` (`scripts/model-gate.sh`) is the `/model` end-to-end gate: it runs
the `TestModelGate*` tests (real server, stub model endpoint, the TUI's own
key handling) and fails unless every one of them ran and passed. CI runs it
in the `Model gate` job.

## Agent orchestration notes

* Each implementation agent gets its own `git worktree` (see
  `EnterWorktree`) rooted at a `feat/*` branch. Agents commit to their own
  branch and never touch `dev` or `main`.
* The orchestrator is the only writer to `dev` and `main`.
* Run `make lint test e2e gate` before merging any branch into `dev`.
* After `dev` → `main` merges and CI is green, the tag job pushes `vA.B.C`;
  `release.yml` then publishes binaries.

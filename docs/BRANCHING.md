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

`.github/workflows/ci.yml` runs on pushes to `main` and on pull requests.
Three jobs run at the same time: the checks with the benchmarks, the model gate
and the e2e tests; the tests with `-race` and Postgres; and the binary's size
with the cross-compile of the release targets. The `Verify` job then fails unless all three succeeded; wait for that
one before merging. The release job on `main` waits for it too. A new part goes
into the `needs` of `verify`. Together they check:

* `gofmt -l` must be empty.
* `go vet ./...`.
* `go build ./...`.
* `go test -race -count=1 ./...`.
* `go test -tags e2e -count=1 ./test/e2e/...` (fake provider; no network), with
  the [walk through the real program](#the-walk-through-the-real-program).

**A pull request to `dev` with documents only** (`evidence/`, `research/`,
`docs/prds/`, no Go file) does not start `ci.yml`; `documents.yml` gives it its
`Verify`. Other Markdown counts as code: tests read some of it, and
`CHANGELOG.md` becomes the release notes. `ci.yml` deletes the three folders
before the Linux tests, so a test that starts to read one fails there. GitHub
looks at the first 300 files of a pull request only: a larger one may get no
`Verify` at all, never a wrong one.

`.github/workflows/arm-mac.yml` runs `go vet` and the tests on an ARM Mac
(`macos-latest`), every day at 04:23 UTC and by hand. `ci.yml` tests macOS on
Intel only, because jobs for the ARM Macs waited until they expired.

* **It takes effect once it is on `main`.** GitHub runs schedules, and offers
  the manual start, only for workflows on the default branch, which is `main`.
  Merging into `dev` alone starts nothing; the next `dev` → `main` merge does.
* The schedule tests `main`. To test `dev`, start it by hand:
  `gh workflow run arm-mac.yml --ref dev`.
* **It does not block a pull request or a release.** It never runs on a push
  or a pull request, and no job in `ci.yml` or `release.yml` waits for it. Do
  not make it a required check. A run started by hand on a branch shows its
  result on that commit, so also in an open pull request from that branch; it
  is for information only.
* It can only read the repository (`contents: read`) and uses no secrets.
* A failed or expired run needs a look, not a hold on other work. A newer run
  for the same branch cancels one that is still waiting.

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
with the other checks.

## The walk through the real program

The `TestTerminal*` tests in `test/e2e/terminal_test.go` build `onlybash`, start
it in tmux with a home folder and a stand-in model of their own, press keys and
read the screen, at 100 and 60 columns. They find what tests of the TUI's model
cannot: lines the terminal breaks inside a word, a screen that is wrong after a
resize, a process that stays behind. They need Linux and tmux and are skipped
without it; in CI, `ONLYBASH_TEST_REQUIRE_TMUX=1` makes that a failure.

```sh
go test -tags e2e -count=1 -v -run TestTerminal ./test/e2e
# with a program that is built already, one case, ten times:
ONLYBASH_E2E_BINARY=$PWD/bin/onlybash go test -tags e2e -count=10 -run TestTerminalScroll ./test/e2e
```

To add a case, write a `TestTerminal…` function:

```go
func TestTerminalHelp(t *testing.T) {
	t.Parallel()
	p := newWalk(t).open(60) // a terminal of 60 columns; more arguments go to onlybash
	p.wait(ready)            // the prompt takes keys
	p.say("/help ")          // the space closes the slash menu, where Enter only completes
	p.wait("a text that must show")
	p.wholeWords()           // no line breaks inside a word
}
```

* Wait for what you expect (`wait`, `waitGone`, `resize`); never sleep. A wait
  gives up after 20 seconds and prints the screen and the end of the daemon's log.
* `wholeWords` knows the words the terminal itself had to break. For lines that
  the program breaks, tell it the text first with `learn`.
* The prompt picks the stand-in's answer: `run: COMMAND` calls bash, `count to N`
  gives N lines, `tell a story` a paragraph; anything else is said back. More
  answers go into `standIn` in `terminal_harness_test.go`.
* At the end of a test, passed or failed, every process of the walk is stopped;
  one that has to be killed fails the test.

## Agent orchestration notes

* Each implementation agent gets its own `git worktree` (see
  `EnterWorktree`) rooted at a `feat/*` branch. Agents commit to their own
  branch and never touch `dev` or `main`.
* The orchestrator is the only writer to `dev` and `main`.
* Run `make lint test e2e gate` before merging any branch into `dev`.
* After `dev` → `main` merges and CI is green, the tag job pushes `vA.B.C`;
  `release.yml` then publishes binaries.

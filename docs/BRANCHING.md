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
feat/y ──┼──▶ dev ──▶ main ──(CI green)──▶ tag vA.B.C and binaries
feat/z ──┘
```

1. Each change has a branch and a worktree of its own, made from `dev`. Commits
   are small, with a prefix: `feat:`, `fix:`, `docs:`, `test:`, `chore:`.
2. It becomes one pull request to `dev`, with its tests, documents and changelog
   entry. It has to work alone: no long chains of branches that wait for each other.
3. It is merged by itself as soon as `Verify` is green.
4. `dev` goes to `main` as a release after about four changes or two hours,
   whichever comes first. A fix for safety goes at once.
5. When `Verify` on `main` is green, the same workflow computes the next version,
   pushes the tag `vA.B.C` and publishes the binaries.

### A release

```sh
git switch -c release-vA.B.C origin/dev
scripts/changelog-cut.sh        # moves the Unreleased entries under the next version
git commit -am "docs: changelog for vA.B.C"
```

Merge that branch into `dev`, then `dev` into `main`, each with a pull request.
Without the first step the release notes come from the git log.

## Versioning

Versioning is derived automatically from the commits since the last tag.

**The project is pre-1.0 and every release is a patch bump**, whatever the
commit types — `v0.8.2` → `v0.8.3` → `v0.8.4`. This keeps the minor stable while
the API is still settling.

The one exception is an explicit `BREAKING CHANGE:` footer, which bumps the
major (`v0.8.4` → `v1.0.0`) so a genuine break is never shipped silently as a
patch. A `!` after the type (e.g. `feat!:`) is not treated as breaking; write
the `BREAKING CHANGE:` footer explicitly when you mean it.

What other programs read is a contract with rules of its own, whatever the number says:
[What may change](programs.md#what-may-change). A change to one of the files named there
goes into the changelog under `### What scripts will notice`, unless it only adds.

## CI

`.github/workflows/ci.yml` runs on pushes to `main` and on pull requests.
Three jobs run at the same time: the checks with the benchmarks, the model gate
and the e2e tests; the tests with `-race` and Postgres; and the binary's size
with the cross-compile of the release targets. The `Verify` job then fails unless
all three succeeded; wait for that one before merging. A new part goes into the `needs` of `verify`. Two more jobs
run the tests on Windows and [walk through the program there](#the-walk-on-windows);
`Verify` does not wait for them, so look at them yourself before merging. The release
job on `main` waits for `Verify` and for both of them: while one is red there is no tag
and no release. Mend it, or run the failed job again, and the release goes on.
A push to `dev` is not tested again. Together they check:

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

**There are no tests on a Mac.** Waiting for a Mac runner held up every merge
and release. `ci.yml` still compiles for both kinds of Mac, and a release has
their files, but nothing runs there: a change to code that only macOS uses
needs a try on a Mac by hand.

The release has builds for linux, darwin and windows, each for amd64 and arm64, as
`onlybash_<version>_<os>_<arch>.tar.gz` or `.zip`, with `checksums.txt`. Its notes are
the version's section of `CHANGELOG.md`. `.github/workflows/release.yml` does the same
for a `v*` tag that a person pushes.

## Local gate before pushing

```sh
make lint test e2e gate
```

`make gate` (`scripts/model-gate.sh`) is the `/model` end-to-end gate: it runs
the `TestModelGate*` tests (real server, stub model endpoint, the TUI's own
key handling) and fails unless every one of them ran and passed. CI runs it
with the other checks.

`scripts/docs-run.py bin/onlybash [PAGE...]` runs the examples of the README and of
`docs/`: commands, settings, API paths, and the flags the text names. CI runs it
too. An example that cannot run without a network goes into its list `NOT_RUN`,
with the reason. What is wrong comes at the end, with what the command said and
the end of the daemon's log.

## When a test fails by chance

A failure that is gone at the second try is still a failure: of the program, of the test, or
of the machine. Between 20 and 31 December 2026 about two in five of them were faults of the
program that people could meet too ([the table](../evidence/card-535/README.md)). **Do not only
run it again.**

1. **Keep what it said.** Another attempt hides the first one. This prints it:

   ```sh
   gh run view RUN --attempt 1 --log-failed -R jymchng/onlybash
   ```

   The walks and the run of the documentation end with the screen and the daemon's log.
2. **Run it again** to know whether the change can be merged: `gh run rerun RUN --failed`.
3. **Make it fail each time.** Many times beside other work, then with the moment held open
   by a channel, a hook or a file that is locked:

   ```sh
   go test -race -count=100 -cpu 1,4 -run '^TestName$' ./internal/PACKAGE
   ```

4. **Say which of the three it was**, in the commit. The usual reasons:

   | What it said | Why | What helps |
   | --- | --- | --- |
   | Windows: "used by another process" | a file is read, replaced or removed while another program has it open | `disk.ReadFile`, `disk.Rename`, `disk.Remove`; it hits people too |
   | "timed out", and all else is fine | the test looked, or moved its clock, before what it waits for was there | wait for the thing itself, never `Sleep` |
   | "version mismatch" | the test saves a session that it read while a turn still wrote | `editSession`, or wait for the turn's end |
   | "race detected" in a test's own variable | something the test started still reads it when the test puts it back | read it before the goroutine starts, or wait for its end |
   | over a time limit | the machine was slow | count the work (`steadytest.Allocated`), not the time |
   | a number or a list that is too long | the test counted something of the whole process, computer or database, and another test had its share | its own process, its own names, or only what it started itself |
   | "address already in use" | a free port was asked for, and given to somebody else before it was used | listen first, then say the port |

5. **Mend it in a pull request of its own, the same day**, the program before the test. The test
   that shows it fails each time without the repair. No test is left out or skipped for this, and
   no limit is made longer unless it is known what takes the time. When the reason is not found,
   open an issue with the test's name and the output of step 1.

## The walk on Windows

`test/windows` does on Windows what a person does: it opens `cmd` and PowerShell in a pseudo
console (ConPTY), as Windows Terminal does, installs the program into a new home, types, and
reads the screen. The model is a stand-in, and the newer version for `onlybash update` comes
from the test itself. `TestDay` is a day of work, `TestNetworkFolderWithoutGit` a computer
without Git, with the project on a share. CI runs it beside the other jobs, in under four
minutes, and keeps every screen for a week as the artifact `windows-screens`, as text and with
its colours (`.ansi`, for `cat`). **Look at them** after a change to what the screen shows: a
test finds what it looks for, a person what is wrong.

```sh
go test -tags e2e -count=1 -v ./test/windows     # on Windows; elsewhere only its own terminal is tested
```

Everything a walk starts is in one job object and ends with it.

## The walk through the real program

The `TestTerminal*` tests in `test/e2e/terminal_test.go` build `onlybash`, start
it in tmux with a home folder and a stand-in model of their own, press keys and
read the screen, at 100 and 60 columns. They find what tests of the TUI's model
cannot: lines the terminal breaks inside a word, a screen that is wrong after a
resize, a process that stays behind. They need Linux and tmux and are skipped
without it; in CI, `ONLYBASH_TEST_REQUIRE_TMUX=1` makes that a failure.

`TestBrowserUI` also starts `onlybash web` and opens it in the Chrome or Chromium that is installed (`CHROMIUM` names
another), headless and without a new dependency (`test/chrome`). It is skipped without one; in CI,
`ONLYBASH_TEST_REQUIRE_CHROME=1` makes that a failure. `ONLYBASH_TEST_SHOTS=FOLDER` keeps its pictures.

`TestPageInFirefox` in `internal/webui` goes the way through the page in the Firefox that is installed, through its own `geckodriver`
(`test/firefox`): signing in, reading, writing, files after `@`, a long question, an answer, the changes. The other tests of the page run in Chrome alone.
`ONLYBASH_TEST_REQUIRE_FIREFOX=1` does for it what the variable above does for Chrome; without it the test is skipped where
one of the two is missing, and in CI outside of the job of the end-to-end tests, which runs it.

The `TestEvery*` tests there start every command and subcommand that the
program names (with `--help`, without arguments and in one sensible use), and
open every screen and slash command at two sizes. A new command fails
`TestEveryCommandStarts` until `uses` in `every_command_test.go` has a use of
it, or `leftOut` says why there is none. `ONLYBASH_E2E_SHOTS=FOLDER` keeps the
screens.

`TestEverySettingCounts` and `TestEverySettingShows` start the program with many of
them set at once and once more without, and look for each in what the model is sent,
in the output, on the screen and in the files. Add yours to a start that is there
(`every_setting_table_test.go`, `every_setting_screen_test.go`).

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
	p.say("/help ")          // the space closes the slash menu
	p.wait("a text that must show")
	p.wholeWords()           // no line breaks inside a word
}
```

* Wait for what you expect (`wait`, `waitGone`, `resize`); never sleep. A wait
  gives up after 20 seconds and prints the screen and the end of the daemon's log;
  so does any other failure of the walk.
* `wholeWords` knows the words the terminal itself had to break. For lines that
  the program breaks, tell it the text first with `learn`.
* The prompt picks the stand-in's answer: `run: COMMAND` calls bash, `count to N`
  gives N lines, `tell a story` a paragraph; anything else is said back. More
  answers go into `standIn` in `terminal_harness_test.go`.
* At the end of a test, passed or failed, every process of the walk is stopped;
  one that has to be killed fails the test.

## Agent orchestration notes

* Each agent has its own `git worktree` and branch, and never touches `dev` or `main`.
* The orchestrator is the only one that merges into `dev` and `main`.

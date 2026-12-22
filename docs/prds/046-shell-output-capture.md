# PRD-046: Shell output capture — constant-cost log, head and tail, full output on disk

Status: proposed · Wave: 2 · Depends on: — · Enables: 048

## Problem

Every `bash` call's output goes to three writers: two head-capped buffers in
the executor and one tail-capped live log in the shell registry
(`internal/sandbox/local.go:96-104`; docker: `docker.go:110-118`;
`internal/runtime/shells.go:128-131`).

1. **The live log is quadratic.** `shellLog.Write` appends, then, once the
   buffer exceeds 1 MiB (`shellLogLimit`, `shells.go:33`), allocates a new
   slice and copies the newest 1 MiB into it — on *every* write
   (`shells.go:106-116`). A command that prints 10 MiB in 4 KiB chunks costs
   **9.1 s of CPU and 5.46 GB of allocation** (PRD-043 appendix;
   `BenchmarkShellLog10MiB4K`). `go test -v ./...`, `npm install`, a verbose
   build or `docker build` easily print that much; the daemon burns a core
   and the garbage collector runs hot while the command itself is cheap.
2. **The model sees the wrong end.** The executor's `cappedBuffer` keeps the
   first 64 KiB of each stream and drops the rest (`local.go:271-297`); then
   `bashResult` → `truncateOutput` keeps the head again within the tool
   output budget (`internal/runtime/tools.go:383-393`). Compilers, test
   runners and linters print their summary and the decisive error *last*.
   The model is told to "write output to a file … and read it with
   offset/limit to see the rest", which means a second full run of a
   possibly slow command and an extra turn.
3. **The rest is gone.** Nothing past the caps is kept anywhere the model or
   person can read later, except the 1 MiB live-log tail of the shell, which
   expires with the shell (`shells.go:97`, `keep: time.Hour`).

## Goal

Capturing output costs O(bytes) regardless of volume; the model gets the
beginning *and* the end of long output in one result; the complete output is
one `read` away without re-running the command.

## Non-goals

- Changing the tool output budget (`MaxToolOutput`, default 64 KiB,
  `internal/core/types.go:222`) or the bash timeout.
- Interpreting output (no "error extraction"): the split is purely by
  position (minimal harness).
- Changing background-shell semantics.

## Design

1. **Ring buffer for the live log.** Replace `shellLog.buf` with a fixed
   1 MiB ring (`internal/runtime/ringlog.go`): `Write` copies into the ring
   in at most two `copy` calls, tracks `total` bytes written and
   `truncated = total > cap`. `String()` linearises once per read. No
   allocation per write after the first.
2. **Head + tail capture in the executor.** Replace `cappedBuffer` with
   `headTailBuffer{head, tail ring}`: the first `max/2` bytes are kept
   verbatim, the newest `max/2` bytes in a ring, and the count of omitted
   bytes in between. Docker and local executors share it
   (`internal/sandbox/capture.go`).
3. **Head + tail in the result.** `truncateOutput` keeps
   `budget·0.4` head bytes and `budget·0.6` tail bytes (cut at line
   boundaries when one is within 512 bytes), joined by
   `... [N bytes omitted; full output: <path>] ...`. UTF-8 boundaries are
   respected as `truncateBytes` does today.
4. **Spill the full output.** When a stream exceeds the executor cap, the
   capture also streams *all* bytes to
   `<session data dir>/tool-output/<tool_call_id>.<stdout|stderr>.log`
   (append-only file, bounded by `ONLYBASH_TOOL_OUTPUT_SPILL_MAX`, default
   64 MiB, oldest-first truncation marker beyond it). The result carries
   `stdout_path`/`stderr_path`. File tools reject absolute paths outside the
   workspace and `--add-dir` folders (`internal/runtime/prompt.go:84-88`),
   so the session's `tool-output/` directory is added to the `read` tool's
   allowed roots as a **read-only** root (not writable by `write`/`edit`, not
   a working directory, not listed in the prompt's folder list). Spill files are removed with the session (the same purge path as
   PRD-029's `sessions/<id>/`).
5. **Docker executor.** Same capture; the spill file is written by the
   daemon on the host side of the pipe, so no container mount is needed.

## Alternatives

- **Raise the caps.** Bigger results crowd the context and the copy cost of
  (1) grows with the cap.
- **`bytes.Buffer` + periodic trim.** Amortises but still copies the window;
  the ring is simpler and constant.
- **Tail only.** Loses the command echo/first error that some tools print
  first; head + tail covers both.

## Compatibility

Result fields `stdout`, `stderr`, `output_truncated`, `*_bytes_omitted` keep
their names and meanings; `stdout_path`/`stderr_path` are additive. The
truncation hint text changes (it now names a path instead of suggesting a
re-run). `GET /v1/shells/{id}` output is unchanged in shape.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S46-1 | `BenchmarkShellLog10MiB4K` on the ring: ≤ 50 ms/op, ≤ 4 MiB allocated, constant allocs | `internal/runtime/ringlog_test.go` |
| S46-2 | Ring returns exactly the newest 1 MiB for random write sizes (property test vs. naive slice) | same |
| S46-3 | `headTailBuffer`: head, tail and omitted count exact for writes straddling the boundaries | `internal/sandbox/capture_test.go` |
| S46-4 | `seq 1 200000` through `bash`: result contains `1` and `200000`, the omitted count, and a `stdout_path` whose file has all 200,000 lines | `internal/runtime/tools_test.go` |
| S46-5 | Output below the cap: no spill file, byte-identical result to today | same |
| S46-6 | Spill file readable with `read` offset/limit (also in `plan` mode); `write`/`edit` to it are refused; other paths in the data dir stay refused | `internal/runtime/permissions_test.go` |
| S46-7 | Purging the session removes its spill files | `internal/store/session_log_test.go` |
| S46-8 | Docker executor parity (skipped without docker, as existing docker tests) | `internal/sandbox/sandbox_test.go` |

## Acceptance

- S46-1 gate met (from 9.1 s / 5.46 GB).
- A live `go test -v ./...` of this repository through the TUI: daemon CPU
  during the run within 5 % of the command's own CPU (`pidstat`), recorded in
  `evidence/`.
- Model gate passes; no golden besides the truncation hint changes.

## Rollout

One PR (`internal/runtime`, `internal/sandbox`). Document the result fields
in `docs/api.md` (tool results) and the spill directory and variable in
`docs/OPERATIONS.md` and `docs/env-vars.md`.

## Implementation notes (wave 2)

- Ring log: `shellLog` keeps the newest 1 MiB in a ring that grows by
  doubling; `BenchmarkShellLog10MiB4K` went from **9.1 s / 5.46 GB / 5,073
  allocs** to **4.0 ms / 2.09 MB / 10 allocs** per op (≈2,270× faster);
  `TestShellLogCostGate` holds allocation under 4 MiB and
  `TestShellLogRingMatchesNaive` checks the window against a naive slice.
- Executor capture: `cappedBuffer` keeps the first half and the newest half
  of each stream with a `[N bytes omitted]` note
  (`TestCappedBufferHeadTail`; `TestLocalOutputCap` updated to the new shape).
- Result truncation keeps 40 % head and 60 % tail on line boundaries
  (`TestTruncateOutputHeadAndTail`).
- Spill: one file per shell, `tool-output/<shell id>.log` in the session's
  state folder, stdout and stderr interleaved (simpler and more useful than
  one file per stream), made only once output passes the tool output budget;
  the result carries `output_path` (`TestBashSpillsCompleteOutput`). The
  `read` tool may open that folder read-only (`TestReadToolOpensSpillFiles`).
  It is removed with the session's state folder on purge.
- Not done: the docker executor shares `newCappedBuffer`, so it gets head +
  tail too; no separate docker test was added (no docker on the build host).

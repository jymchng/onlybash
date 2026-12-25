# PRD-038: Profile-guided optimization for the shipped binary

Status: proposed · Wave: 4 · Depends on: 036 (size gate), 039–042 (regenerate the profile after them) · Enables: —

Measured at the v0.8.133 dev tree, Go 1.27.4, linux/amd64.

## Problem

1. **The build is not profile-guided.** No `default.pgo` exists anywhere in
   the tree, so `go build` compiles with the generic heuristics even though
   the toolchain supports PGO (`-pgo` defaults to `auto` and picks up
   `cmd/onlybash/default.pgo` when present).
2. **The binary has a small number of very hot, very large functions** where
   inlining and branch layout matter: `internal/tui` is 903,089 B of symbols
   and its `model.update` alone is 56,496 B; `store.(*Memory).Save` is
   13,673 B; `runtime.(*EngineImpl).Run` is 19,927 B; `goalflow.Diff` is
   13,033 B. PGO is exactly the mechanism that specializes these without a
   rewrite.
3. **A preliminary A/B shows the direction and the noise.** A merged
   profile from the TUI and store benchmark suites, applied with
   `go test -pgo=…`, gave (single runs; the machine is noisy):

   | Benchmark | Without PGO | With PGO | Direction |
   | --- | ---: | ---: | --- |
   | `View1000` | 408,620 ns | 304,967 ns | −25 % |
   | `ListEvents` | 25,090 ns | 20,146 ns | −20 % |
   | `ListTasks` | 271,725 ns | 258,450 ns | −5 % |
   | `ScrolledUpdate` | 2,056,717 ns | 1,933,277 ns | −6 % |
   | `Burst20Runes` | 75–178 µs (3 runs) | 70–82 µs (3 runs) | lower median |
   | `AppendEvent` | 3,508 ns | 3,913 ns | +11 % (regression) |
   | `KeyRune` | 266–383 µs | 327–498 µs | inconclusive |

   The point of this PRD is to turn that into a statistically defensible
   decision (benchstat, repeated runs), not to trust one run.
4. **PGO costs binary size.** The same profile built into the real binary:
   19,763,463 B versus 19,599,623 B, i.e. **+163,840 B (+0.84 %)**. That is
   acceptable only if the speed win is real, which the gate below decides.

## Goal

A committed, reproducible PGO profile plus a script that regenerates it from
a fixed workload, wired into every build recipe, accepted only if a
statistical A/B shows a real speed win at ≤2 % size cost, with no functional
change.

## Non-goals

- Changing any code to suit the profile (that is 039–042's job).
- Per-platform profiles: a Go PGO profile is architecture-independent and
  cross-compiles unchanged.
- Shipping the profile as a runtime asset; it is a build input only.
- Using PGO to hide a regression: a benchmark that gets worse is a gate
  failure, not an average.

## Design

### 1. Profile generation

New `scripts/pgo-profile.sh`:

1. Run a fixed benchmark set with `-cpuprofile` into `$TMPDIR/pgo/`:
   - `internal/tui`: `BenchmarkView1000`, `BenchmarkScrolledUpdate`,
     `BenchmarkKeyRune`, `BenchmarkBurst20Runes`, `BenchmarkRenderAssistantStyled`,
     `BenchmarkRenderToolStyled`;
   - `internal/store`: `BenchmarkListEvents`, `BenchmarkAppendEvent`,
     `BenchmarkListTasks`, `BenchmarkMemorySave`;
   - `internal/runtime`: `BenchmarkTranscriptSize`, `BenchmarkTranscriptSave`,
     `BenchmarkTranscriptPrune`, `BenchmarkContextBreakdown`;
   - `internal/model`: `BenchmarkAnthropicStreamParse`;
   - `internal/api`: `BenchmarkStreamDelivery`.
2. Merge with `go tool pprof -proto` into `cmd/onlybash/default.pgo`.
3. Print the profile size and the top 20 hot functions so the diff is
   reviewable.

The workload is a proxy: the TUI and store benchmarks exercise the same
functions as a live session (render cache, event append, autosave, stream
decode). The script's benchmark list is the definition of "representative"
and changes only with evidence.

### 2. Build integration

With `cmd/onlybash/default.pgo` committed, `-pgo=auto` (the default) applies
it to `go build`, `make build`, goreleaser and the CI build. No flag change
is needed; the recipes from 036 are unchanged. `go version -m bin/onlybash`
then reports `-pgo=...` in the build settings, which CI asserts.

`make test` and `go test ./...` are unaffected semantically; the Makefile
passes `-pgo=off` to keep test timings comparable and to avoid a stale
profile slowing test builds.

### 3. Regeneration policy

- Regenerate after 039–042 land (their hot paths change).
- Regenerate when the release notes say a major dependency changed.
- Every regeneration PR carries the benchstat output and the size delta.

### 4. CI gate

A new non-blocking-at-first job `bench-pgo`:

1. builds the benchmark binaries with and without the profile;
2. runs the S38 set `-count=10`;
3. compares with benchstat (`-confidence 0.95`);
4. fails if the geomean is not ≥5 % better, if any benchmark regresses by
   more than 3 %, or if the binary grows by more than 2 %.

The job becomes required once it has run green for one release.

## Alternatives

- **`-gcflags` hand tuning** (`-l=4`, `-d=ssa/...`): global, unmeasured
  trade-offs, and they regress as the code changes. PGO adapts.
  What PRD-036 does since card #421 is something else: `-l` for ten named
  packages that work at start, on files or around a process, measured before
  and after, and only to make the file smaller. Hot packages are not among
  them, so a profile would still decide what is inlined there.
- **Rewrite the hot functions first, PGO later.** 039–042 do that; PGO is
  complementary and cheap. The order in this set is deliberate: hot-path
  PRDs first, profile last.
- **Ship with no profile because one benchmark regressed.** The provisional
  `AppendEvent` +11 % is exactly what the benchstat gate is for; if it holds
  up, the profile is adjusted or PGO is dropped.

## Compatibility

- No source behaviour changes; PGO only changes compiler decisions.
- The profile is a build input: no runtime file, no new setting.
- Cross-compilation for all six targets works unchanged.
- Binary size grows by the measured ≤2 %; 036's budget is raised by that
  amount in this PR if the gate passes.

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- `go test -race ./...` and the e2e suite on the PGO build;
- the model gate (`scripts/model-gate.sh`), which exercises the TUI's key
  handling end to end;
- `testdata/inventory.golden` (036) unchanged;
- all six release targets built with the profile.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S38-1 | `scripts/pgo-profile.sh` produces `cmd/onlybash/default.pgo` and a top-functions report | script selftest |
| S38-2 | benchstat over `-count=10`: geomean ≥ 5 % improvement across the S38 set | `bench-pgo` CI job |
| S38-3 | No benchmark in the set regresses by more than 3 % | same |
| S38-4 | The linux/amd64 binary grows by no more than 2 % (19,763,463 B measured) | `scripts/binary-size.sh --json` |
| S38-5 | `go version -m` on the release artifact contains `-pgo=` | CI |
| S38-6 | `go test -race ./...`, e2e and the model gate pass with the profile | CI |

## Acceptance

- benchstat (95 % confidence, 10 runs) shows a ≥5 % geomean speedup on the
  S38 set and no benchmark worse by >3 %.
- Shipped linux/amd64 size ≤ 2 % over the 036 budget (measured cost
  +163,840 B, +0.84 %).
- The profile is committed at `cmd/onlybash/default.pgo`, regenerated by the
  script, and the release artifact reports it.
- If the gate fails, no profile is committed, the PRD records the benchstat
  output, and PGO is dropped without touching the code.

## Rollout

Land 039–042 first, then generate the profile from the improved tree, run the
A/B, and commit `default.pgo` only if the gate passes. The CI job starts
non-blocking and becomes required after one green release.

## Implementation note (P152 wave 4, 2026-12-21)

Evaluated and **dropped**: the gate failed. `scripts/pgo-profile.sh` merged the
benchmark profiles into a 52,484 B `default.pgo`; a benchstat A/B (10 runs,
95 %) showed the TUI geomean 10.70 % worse and the store geomean 14.06 %
worse (`ScrolledUpdate` +15.15 %, p=0.019; `ListEvents` +27.98 %, p=0.005),
against a required ≥ 5 % improvement and no regression over 3 %. Only
`TranscriptSave` improved significantly (-20.20 %). The profile also cost
+147,456 B (+0.91 %), 16,408,736 B versus 16,261,280 B. No profile is
committed and no code changed; the regeneration script stays for a later
re-evaluation. Evidence: `evidence/168-pgo-gate.txt`.

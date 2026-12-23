# PRD-036: Release builds, reproducible artifacts and a binary-size budget

Status: proposed · Wave: 1 · Depends on: — · Enables: 037, 038

Measured at the v0.8.133 dev tree (Go 1.27.4, linux/amd64, 8 cores) unless a
row says otherwise. Every number below was produced with the commands named
in the Design section.

## Problem

1. **The release build is not the build anyone measures.** Three recipes
   disagree:
   - `make build` (`Makefile:4`, `:10-12`) passes `-trimpath` and only
     `-X main.version=...`: no `-s -w`, so the local artifact is 27,801,267 B
     with full DWARF.
   - `.goreleaser.yml` passes `-s -w -X ...` but no `trimpath`, so shipped
     binaries embed build paths.
   - CI's "build binary" step (`.github/workflows/ci.yml:50`) builds
     `go build -trimpath -o bin/onlybash` and never strips.
   The same program therefore has two very different sizes: 27.8 MB locally,
   19.6 MB shipped, and only the latter is what users download.
2. **There is no size budget.** Nothing fails when a dependency or feature
   adds megabytes. The measured cost of one decision shows the stakes: the
   Postgres driver and its transitive graph account for 4,198,400 B of the
   stripped binary (PRD-037).
3. **The file is dominated by metadata that scales with code.** A stripped
   build is:

   | Section | Bytes | Share of 19,599,623 |
   | --- | ---: | ---: |
   | `.text` | 9,084,081 | 46.3 % |
   | `.gopclntab` | 7,075,605 | 36.1 % |
   | `.go.type` | 1,881,912 | 9.6 % |
   | `.rodata` | 735,353 | 3.8 % |
   | `.noptrdata` + `.data` | 817,779 | 4.2 % |
   | everything else (headers, build id, module info) | ~4,893 | < 0.1 % |

   `.gopclntab` (function names, pc tables, file tables) and `.go.type` grow
   with code and types, so removing a byte of reachable code removes more
   than a byte from the file: excluding the pgx graph removed 1,539,535 B of
   attributed code symbols and 4,198,400 B of file (≈2.7×).

   The remaining suspects were checked and are small: `.rodata` is 735,353 B
   (3.8 %), and the embedded defaults are 4,908 B (`providers.json`), 6,700 B
   (`settings-init.json`) and 18,232 B (Claude Code env-var docs) - there is
   no duplicated embedded asset to remove. There is no test-only code linked
   either (`go tool nm` finds no `_test` or `testmain` symbol), and the only
   build tags in the tree are per-platform files (`proc_unix/windows`,
   `input_escape_*`, memory locking, control-socket peer credentials,
   sandbox), none of which removes a feature from a shipped target.

4. **Reproducibility is untested.** With `-trimpath -ldflags="-s -w"`, two
   consecutive builds hash identically (`8da682bc329da9daa278f382afd393757047d3d0e46e1bd441f12f59ee3ea578`),
   but no CI job checks it, so a flag change could silently break it.

## Goal

One canonical release build recipe, shared by the Makefile, goreleaser and
CI, with:

1. the same flags everywhere (`CGO_ENABLED=0 -trimpath -ldflags "-s -w -X ..."`);
2. a committed size budget for linux/amd64 that CI enforces, with a report
   that attributes bytes to modules so a regression is actionable;
3. a reproducibility check (two builds, same sha256);
4. a feature inventory captured as a golden file so every later PRD in this
   set can prove it preserved what shipped.

## Non-goals

- Removing a feature, a provider, a command or a build tag that excludes
  shipped functionality. The gate builds the full binary.
- External linkers, UPX or post-link binary rewriting: they change runtime
  behaviour (unpack cost, antivirus flags, broken `pprof`).
- Per-target budgets for darwin/arm64/windows (reported, not enforced; sizes
  differ by platform).
- Startup time. Already measured: `onlybash --version` ≈ 10 ms wall,
  14.8 MB max RSS; `onlybash server` answers `/healthz` in 118 ms with
  3.8 MB VmRSS. This PRD only requires that the gate build does not change
  them by more than 10 %.

## Design

### 1. Canonical flags and the measured cost of each

Measured on this tree (`go build ... ./cmd/onlybash`):

| Flags | Bytes | Delta vs previous |
| --- | ---: | ---: |
| none (cgo on) | 27,801,267 | — |
| `-w` | 21,330,191 | −6,471,076 |
| `-s` | 19,599,623 | −8,201,644 total (`-s` implies `-w`) |
| `-s -w` (no trimpath) | 19,616,007 | −8,185,260 |
| `-trimpath -s -w` | 19,599,623 | −16,384 |
| `CGO_ENABLED=0 -trimpath -s -w` | 19,550,368 | −49,255 |

`-s` is the flag that matters: it drops the symbol table and DWARF. Panic and
`pprof` stack traces keep working because `.gopclntab` is not removed.
`trimpath` saves 24,026 B on an unstripped build and 16,384 B on a stripped
one; it is kept for reproducibility and for not leaking build paths into
DWARF-carrying dev artifacts.

The canonical recipe is a single Makefile variable:

```make
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
GOFLAGS_BUILD := -trimpath
```

`make build`, `make install` and the goreleaser build use it. `make run`
(and `go run`) keep the unstripped form because they are for developing.

### 2. goreleaser

`.goreleaser.yml` gains `flags: [-trimpath]` and keeps
`env: [CGO_ENABLED=0]` and the existing `-s -w -X ...` ldflags. The
release workflow already publishes the artifact; nothing else changes.

### 3. Size report and budget

New `scripts/binary-size.sh`:

```sh
scripts/binary-size.sh            # human report
scripts/binary-size.sh --json     # for CI annotations
scripts/binary-size.sh --check    # exit 1 when over budget
scripts/binary-size.sh --timing   # startup probes (--version, server /healthz, RSS)
```

It builds `linux/amd64` with the canonical recipe into a temp dir, then
prints:

- the file size and the `size -A` section table;
- per-module attribution: `go tool nm -size` symbols mapped to import paths
  from `go list -deps`, grouped by `go list -m` module (the method used for
  the numbers in this PRD);
- the package/module count (`go list -deps | wc -l`, `go list -m all | wc -l`;
  today 332 and 59).

The budget is one constant in the script, `SIZE_BUDGET=19700000`, with a
comment naming the PR that raised it last. Raising it is a reviewed diff,
not an accident.

A new CI job in `ci.yml` runs `--check` after the existing verify job; it
uses the same Go version matrix as the build. `docs/OPERATIONS.md` gets a
"Binary size" row under its budgets.

### 4. Reproducibility

The script builds twice with the same inputs, compares sha256, and fails on a
mismatch. For that to hold, every injected value is deterministic: the
version and commit come from git, and the build date is the commit timestamp
(`git log -1 --format=%cI`), never the wall clock. `vcs.modified=false` is
required (release builds from a clean tree). Two builds of this tree already
hash identically (`8da682bc…`), so the check protects an existing property.

### 5. Feature inventory golden

New `internal/server/inventory_test.go` and `cmd/onlybash/inventory_test.go`
write (or compare with `-update`) `testdata/inventory.golden`:

- every API route registered on the assembled handler (chi.Walk);
- every CLI command in `subcommands` and every top-level flag;
- every provider in `internal/config/defaults/providers.json`;
- every settings key that `config.Settings` reads (reflection over its JSON
  tags);
- the tool names `buildTools` registers for a default config.

Later PRDs in this set run this test unchanged; a diff in the golden file is
a functional change and must be explained in the PRD that causes it.

## Alternatives

- **Gate only the goreleaser artifact in the release workflow.** Catches a
  regression after it is tagged, and developers never see the number. The
  gate belongs in PR CI on the same recipe.
- **Use `-w` only.** 21,330,191 B, 1.7 MB larger than `-s`, for DWARF that no
  shipped artifact needs.
- **UPX or `objcopy --strip-all`.** UPX trades 2–3× compression for
  decompression at every start and trips security scanners; `--strip-all`
  would remove `.gopclntab` and break panics/pprof. Rejected.
- **A separate `onlybashd` daemon binary.** Would cut the TUI out of the
  server artifact, but the product is documented as a single binary
  (`docs/ARCHITECTURE.md`: "Single binary") and the owner's instruction is to
  preserve every functionality in the shipped binary. Rejected.

## Compatibility

- No runtime behaviour changes; same code, same features.
- Release binaries are still debuggable with `pprof`/panic traces (pclntab
  is kept); interactive `dlv` debugging of a release artifact is degraded by
  design (`-s`). Dev builds are unchanged.
- The budget is a CI policy, not a runtime limit.

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- building all six release targets (linux/darwin/windows × amd64/arm64);
- running `go test -race ./...`, the e2e suite and `scripts/model-gate.sh`;
- running `scripts/cli-smoke.sh` against the gate binary;
- requiring `testdata/inventory.golden` to be byte-identical before and
  after (it is created here and consumed by 037–042).

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S36-1 | `make build` produces exactly the same sha256 as `scripts/binary-size.sh`'s build for the same `-X` inputs | `scripts/binary-size.sh` selftest |
| S36-2 | A second build of the same commit hashes identically (reproducible) | CI job |
| S36-3 | `--check` exits 0 at 19,550,368 B and 1 at 19,700,001 B | script unit test (fixture size) |
| S36-4 | `go version -m` on the artifact shows `-trimpath=true`, `CGO_ENABLED=0`, `-s -w` | CI job |
| S36-5 | The six release targets still build with the canonical flags | CI cross-compile step |
| S36-6 | `inventory.golden` matches on the unmodified tree | `internal/server/inventory_test.go`, `cmd/onlybash/inventory_test.go` |
| S36-7 | Startup does not regress: `--version` p50 ≤ 11 ms, server `/healthz` ≤ 135 ms, max RSS ≤ 10 % over 14.8 MB | `scripts/binary-size.sh --timing` |
| S36-8 | `scripts/cli-smoke.sh` passes against the gate binary | CI / manual |

## Acceptance

- The linux/amd64 artifact built by `make build` is ≤ 19,700,000 B
  (today 19,550,368 B with CGO off) and is byte-identical to the
  goreleaser-equivalent build for the same version inputs.
- `scripts/binary-size.sh --check` is wired into CI and fails on a
  deliberate +1 MB patch (verified in the PR).
- `.goreleaser.yml` contains `flags: [-trimpath]`; the release artifact's
  `go version -m` shows it.
- `testdata/inventory.golden` exists and is green.
- `go test -race ./...`, e2e and the model gate pass; startup numbers are
  within S36-7.

## Rollout

Land the Makefile/goreleaser flags and the script (one PR), then the CI job
and the inventory golden (same PR or a follow-up). No user-visible change
beyond smaller local artifacts. Later PRDs in this set (037–042) use the
script's numbers as their evidence and the inventory as their preservation
gate.

## What takes the room, and what not to link again

A byte of code or data costs about two bytes of file, sometimes three:
`.gopclntab` and `.go.type` grow with it. To see what a build is made of, run
`scripts/binary-size.sh`; to see who brings a package, run `go mod why PACKAGE`.
`TestNotLinkedAgain` (`cmd/onlybash`) names a package of this table that comes
back.

| Not linked | Came with | Instead | Saved (linux/amd64) |
| --- | --- | --- | ---: |
| `net/http/pprof`, `expvar`, with `runtime/pprof`, `internal/profile`, `text/tabwriter` | `chi/v5/middleware`, of which one function was used | `recoverer` in `internal/api/routes.go` | 512,000 B |
| `archive/zip` | `internal/update`, which reads a `.zip` only on Windows | `unpack_windows.go`, `unpack_other.go` | 86,016 B |
| copies of `lipgloss.Style` (about 700 B each) at every `Render` call | the TUI's style set | `style` in `internal/tui/render.go`, a pointer to it | 147,456 B |

The second and third row were measured on the branch with all queued changes.

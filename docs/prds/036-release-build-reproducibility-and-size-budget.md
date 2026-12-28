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

The budget is one constant in the script, `SIZE_BUDGET=50000000`. Since
2026-12-28 it only catches accidents: size does not limit features, and the
budget is raised when one needs more.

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
| S36-3 | `--check` exits 0 at 19,550,368 B and 1 at 30,000,001 B | script unit test (fixture size) |
| S36-4 | `go version -m` on the artifact shows `-trimpath=true`, `CGO_ENABLED=0`, `-s -w` | CI job |
| S36-5 | The six release targets still build with the canonical flags | CI cross-compile step |
| S36-6 | `inventory.golden` matches on the unmodified tree | `internal/server/inventory_test.go`, `cmd/onlybash/inventory_test.go` |
| S36-7 | Startup does not regress: `--version` p50 ≤ 11 ms, server `/healthz` ≤ 135 ms, max RSS ≤ 10 % over 14.8 MB | `scripts/binary-size.sh --timing` |
| S36-8 | `scripts/cli-smoke.sh` passes against the gate binary | CI / manual |

## Acceptance

- The linux/amd64 artifact built by `make build` is ≤ 50,000,000 B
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
| copies of the TUI's `model` (8.6 KB) at every call of some 220 methods that only read it, with a map of the whole struct for each | value receivers | `func (m *model)`; see the comment at `model` | 401,408 B |
| `CHANGELOG.md` as plain text | `/changelog` | `internal/changelog/releases.md.gz`, written by `scripts/changelog-cut.sh` | 98,304 B |
| `sync.OnceValue` inlined into every `lazyregexp.New`: three functions for each of 109 patterns, and code that builds them at start | the lazy patterns | a plain struct literal, which the linker finds in the data | 163,840 B |
| `slices.SortFunc` for a type of our own: its own copy of the whole sort, 8 to 22 KB for each type | three sorted lists | `sort.Slice`, one copy for all | 57,344 B |
| `slices.SortFunc` and `SortStableFunc` for nine more types of our own (card #439; #445 did the last three and `internal/calls` has a test) | newer code | `sort.Slice` and `sort.SliceStable`; a split into two lists for the search in `/plugin` | 118,784 B |
| more copies of the TUI's `model`: every `return m, cmd` of `update`, `handleEvent` and `updateFlow` made one, and `layout` and others took one | value receivers of methods that change the model | they change the model of their caller, which is `Update`'s or `View`'s own copy | 86,016 B |
| copies of the TUI's `Options` (968 B) at every call of 34 functions that only read them (card #343) | value parameters | `o *Options`; `TestOptionsAreNotCopied` | 28,672 B |
| `fmt.Errorf` with `errors.New` at each of some 1,150 calls: Go 1.26 inlines both, about 110 B a call (card #396) | Go 1.26 | `errs.Errorf`, the same function not inlined; `TestErrorfIsUsed` names a call of the other | 131,072 B |
| the writes of `strings.Builder`, with the growing of its buffer, at every use in the TUI (card #396) | inlining | `textBuilder` in `internal/tui`; what collects a streamed answer, and the packages on the way of a request, keep `strings.Builder` | 139,264 B |
| `errBadRequest`, `errNotFound`, `NewError` (API), `fail` (goal-max), `problem` (plugins) at every error (card #396) | inlining | `//go:noinline` | 28,672 B |
| `indentedLines`, `newStyles`, `stylesFor`, `goalViewNote` at every use in the TUI (card #396) | inlining | `//go:noinline` | 8,192 B |
| a function that compares two values, for each struct type that can be compared and is in the file (card #421) | the type's descriptor | a first field `_ [0]func()`, of size 0, in 65 large structs that nobody compares | 36,864 B |
| 180 more cold helpers, each at 3 to 34 places (card #421) | inlining | `//go:noinline` | 204,800 B |
| the schemas of the tools, written out as maps: some 130 B of code for each entry (card #421) | a map literal is code | `stringSchema`, `typeSchema`, `enumSchema`, `objectSchema` as calls | 8,192 B |
| `http.Header.Set` and the writes of `strings.Builder` outside the TUI (card #421) | inlining | `calls.SetHeader` (`TestSetHeaderIsUsed` names a use of the other) and `calls.Builder` | 53,248 B |
| comparison functions of 20 structs, and some 75 cold functions at every use, in the TUI and the commands (card #421) | structs that are compared nowhere; inlining | a first field `_ [0]func()`; `//go:noinline` | 159,744 B |
| the last copies of the TUI's `model`, its prompt field (5 KB) and its `Options` in the frames of functions with many calls (card #421) | `was := m` in `Update`, `still := *m`, the methods of `textinput.Model` | `updated` and `setUp` on a pointer, `copied()`, `promptInput`; `TestModelIsNotCopied`, `TestPromptInputIsNotCopied`, `TestOptionsAreNotCopied` | 106,496 B |
| inlining in NATS, its compression and the Postgres driver, which wait for a server (card P22) | inlining | `NOT_INLINED_MODULES` in the Makefile. The driver: 3.7 % more instructions for a task written, 1.0 % for one read, 0.1 % for a list of 200 | 241,664 B |
| inlining in `internal/rmcheck` and `internal/rulecheck`, which look at one command before it runs and at the rules of the settings (card #443) | inlining | `NOT_INLINED` in the Makefile. Instructions counted by the processor: `git status` 8,216 instead of 8,182, a line with a loop and a pipe some 4 % more, a rule 1,092 instead of 1,326 | 12,288 B |
| the reading of Codex', Gemini CLI's and Cursor's files for `/import`, written in Go (card #443) | 60 functions that run once | `import.js`, packed, for the JavaScript engine that is there for workflows, and less Go around it | 81,920 B |
| `github.com/nats-io/nats.go/jetstream`, a second client for the same server calls | the NATS transport | `nats.JetStreamContext`, in the package `nats.go` that is linked anyway | 495,616 B |

The second and third row were measured on the branch with all queued changes; the
others with Go 1.26.12, one after the other.

`//go:noinline` is for errors, usage texts and drawing. A function that runs for
each token, event or request stays as the compiler wants it. To find the next
one, build with `-gcflags='github.com/jymchng/onlybash/...=-m=2'` and count
"inlining call to" by function: calls times cost. For the standard library's
functions, add up the bytes of `go tool objdump` by source line: that found the row of the `model`. With nothing inlined in our own
packages (`=-l`) the file was 1,433,600 B smaller; that is the most this can give.

A large value on the stack costs more than its copy. For each call a function
has a map of which words of its frame hold pointers: calls times frame. In
`launchChat` 238 calls and a frame of 8.7 KB made 33 KB of maps, in `Update` 39
calls and two models 17 KB. So a large value belongs behind a pointer that a
function which is not inlined returns, and a block with its own calls into a
function of its own.

### When a struct must not get `_ [0]func()`

`a == b` then no longer compiles, which is easy to see. Two such values inside an
interface compile and **panic when the program runs**. So a struct does not get the
field when its value, not a pointer to it, can be

- an error (`err == target`), or the key of a `context` value;
- a key of a map or `sync.Map` whose keys are an interface, or an `any` that is
  compared with `==`, `!=` or `switch`;
- a type argument for `comparable`, or compared in a test: leave it comparable
  rather than change the test.

`reflect.DeepEqual` and JSON are fine with it. The field pays from some 200 bytes of
comparison function on: many strings or interfaces, not a few numbers.

For card #421 a program with `go/types` listed every comparison, switch, context key,
map and `sync.Map` key of an interface type in our packages (linux/amd64), and every
place where a struct with the field becomes an interface. None can meet the other:
the comparisons are of `io.EOF` and the like, of pointers and of `sync.Map` keys that
are text, and the structs become interfaces only to be written as JSON or sent as a
`tea.Msg`, which nothing compares. `TestUncomparedStructs` watches the first two
points and maps with open keys; the rest is for the reviewer.

### Build flags that make it smaller (card #421)

| Flag | What it does | Saved on dev 8cdf0284 |
| --- | --- | ---: |
| `-ldflags -funcalign=16` | a function starts at a multiple of 16 bytes, not 32 (the default on amd64): less empty space | 143,360 B |
| `-gcflags=PACKAGE=-l` for ten packages (`NOT_INLINED` in the Makefile) | nothing is inlined in them | 159,744 B more |

The Makefile is the one place for the flags; `TestReleaseFlags` compares
`.goreleaser.yml` with it. `go install` without them gives a larger program that
does the same.

The ten packages work at start, on settings and files, or around another
process. `internal/server` and `lib/pq` would give 45,056 B and 49,152 B more
and stay as they are, because requests go through them; so do `internal/mcp`,
`internal/sandbox`, `internal/snapshot` and `internal/memory`, which work during a
turn. Measure before adding a package.

On 2026-12-25 more packages of this kind joined them: 20 of ours and 15 patterns
of the standard library (certificates, MIME, archives, templates, the compiler of
regular expressions). 225,280 B less, 30,650,530 to 30,425,250 B on dev a1e9c00e.
Counted by the processor: drawing and reading a streamed answer take as many
instructions as before (0.1 % more at most), a start 6.84 million instead of 6.78.
The table on top is older; the Makefile has the list.

Card #439 added ten patterns of the standard library: the keys and signatures of a
new connection (`crypto/ecdh`, `ecdsa`, `ed25519`, `elliptic`, `rsa`, `cryptobyte`),
`log/...`, `html`, `math/big`, `os/exec` and `os/signal`. 245,760 B less. Counted by the
processor in alternating runs against a local server: a request over TLS 0.1 % more
instructions, which is within the noise, a new TLS connection 0.6 % more; drawing,
typing, a streamed answer and a turn of the server as before; a start about 1 % more.

Measured and left out:

| Not done | Saves | Why |
| --- | ---: | --- |
| no inlining in `crypto/tls` | about 74,000 B | a request takes 2.6 % (HTTP/1) and 7.3 % (HTTP/2) more instructions |
| `-funcalign=8`, `4`, `1` | 139,264, 192,512, 245,760 B | as many instructions, but the cycles are not clear: with 1 a stream of the model takes 3 % more, with 8 it takes 3 % fewer, and two equal programs already differ by 1 to 2 % |
| no inlining in `internal/mcp` | 53,248 B | works during a turn; speed not measured |
| `compress/...`, `net/netip`, the vendored `x/net` and `x/text`, eight small modules | 8,192 to 12,288 B each | too little; unpacking an answer is a hot loop |
| `sort.SliceStable` in `LoggedEvents` | not measured alone | reading 2,000 logged events takes about 10 % more instructions |
| `-d=maxshapelen=1`, `-d=noopendefer=1` | nothing | the file grows |


### What a build is made of (card #396)

The branch of card #396 on card #393 (e6532e13), 19,382,434 B, linux/amd64,
Go 1.26.12.

| Part of the file | Bytes |
| --- | ---: |
| Code (`.text`) | 9,740,465 |
| Function tables (`.gopclntab`): names, lines, inlined calls | 6,377,901 |
| Constants, types, stack maps (`.rodata`) | 2,500,633 |
| Data | 724,067 |

A byte of code brings about two thirds of a byte of function table with it. By
the name of the symbol, tables not counted:

| Code and data of | Bytes |
| --- | ---: |
| our own packages | 5,107,245 |
| of which `internal/tui` | 1,271,113 |
| of which `internal/runtime` | 689,490 |
| of which `internal/server` | 564,149 |
| of which `cmd/onlybash` | 435,360 |
| of which `internal/config` | 301,618 |
| of which `internal/store` | 220,258 |
| `go:func.*`, tables for the garbage collector and inlined calls | 1,331,632 |
| the standard library's `crypto/...` | 1,084,759 |
| Go's `runtime` | 777,445 |
| `net/http` | 422,649 |
| `lib/pq` and `database/sql` | 251,488 |
| `nats.go`, with `klauspost/compress`, `x/crypto` and `encoding/gob`, which it links | 330,370 |
| `charmbracelet/...` and `clipperhouse/...` | 255,397 |
| `slices`: a copy for each type | 136,434 |
| functions that compare two structs (`type:.eq`) | 123,761 |

The largest functions are `launchChat` (49,937), `tui.(*model).update` (43,630),
`runtime.(*EngineImpl).Run` (29,302), `tui.(*model).handleEvent` (20,878),
`server.(*Executor).executeTracked` (18,885) and `tui.flowEventRow` (18,445).
Embedded files: `releases.md.gz` 67,038, `claude-code-env-vars.txt` 18,294,
`settings-init.json` 6,700, `providers.json` 5,062.

Linked for one small thing: `text/template` (23,050; `termenv` imports it and its
start keeps part of it), `archive/tar` (22,087; unpacking an update),
`net/http/httputil` (20,633; the proxy to a remote host) and `text/tabwriter`
(7,795; the tables of five commands). None is worth code of our own yet.

### What a build was made of before card #255

v0.8.157 and the branch with all queued changes (b7c9b3c), before card #255;
linux/amd64, Go 1.27.1. CI's Go 1.26 builds files about 170,000 B smaller.

| Part | v0.8.157 | All queued | Change |
| --- | ---: | ---: | ---: |
| The file, as released | 18,751,648 | 20,074,656 | +1,323,008 |
| Go's standard library | 4,569,111 | 4,612,314 | +43,203 |
| onlybash's own packages | 3,648,890 | 4,209,344 | +560,454 |
| of which `internal/tui` | 1,071,106 | 1,274,440 | +203,334 |
| of which `internal/runtime` | 414,464 | 537,397 | +122,933 |
| of which `internal/rmcheck` | 0 | 62,565 | +62,565 |
| of which `internal/netenv` | 0 | 27,462 | +27,462 |
| of which `internal/server` | 435,649 | 458,963 | +23,314 |
| `lib/pq` | 188,368 | 188,368 | 0 |
| `nats.go` | 188,157 | 188,157 | 0 |
| `klauspost/compress` (for `nats.go`) | 93,071 | 93,071 | 0 |
| `uax29` (for `lipgloss`) | 71,117 | 71,117 | 0 |
| each other module | under 50,000 | under 50,000 | under 1,000 |

Below the first row these are the symbols that carry a package's name
(`go tool nm -size` on an unstripped build). The rest of the file is tables of
the linker: with all queued changes `.text` has 9,920,081 B, `.gopclntab`
6,849,951, `.go.type` 1,699,488, `.rodata` 931,353 and the data 652,355.
The largest embedded file is `CHANGELOG.md` (card #214): 136,574 B, and it grows
with every release. The next three have 30,000 B together.

What the queued cards added. Each branch was built against the commit it stands
on; a file grows in steps of 4,096 B, so small numbers are rough.

| Card | Added |
| --- | ---: |
| #214 release notes (136,574 B of it is `CHANGELOG.md`) | 180,224 |
| #148 critical paths | 122,880 |
| #147 auto mode asks | 106,496 |
| #142 read images | 69,632 |
| #165 find a conversation | 57,344 |
| #150 rules like Claude Code | 49,152 |
| #135 dead rules | 45,056 |
| #201 first minutes | 40,960 |
| #196 two places | 36,864 |
| #111 cold start | 24,576 |
| #215 scroll to top | 20,480 |
| #114, #136, #163 | 16,384 each |
| #138, #146, #176 | 12,288 each |
| #123, #174 | 8,192 each |
| #110, #129, #168, #195, #222 | 0 |

#147 and #150 are their branch less the four cards it stands on. These branches
hold work of other cards that cannot be taken off, so the number is for all of
it: #194 479,232 (with #143, #147, #148, #150 and more), #143 323,584,
#162 192,512, #213 180,224, #225 159,744, #172 143,360, #181 90,112,
#141 65,536, #175 49,152, #139 40,960, #167 32,768. They overlap: do not add
them up.

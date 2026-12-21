# PRD-043: Ergonomics and performance study (v0.8.137)

Status: proposed · Wave: — · Depends on: — · Enables: 044–053

## Why another study

PRDs 000–042 are all implemented or closed. They removed the large
algorithmic costs inside the TUI, the store, the event pipeline and the
binary. This study looks at what a person still *feels* when using OnlyBash
on v0.8.137 (`dev` at `f159a1d`): time spent waiting on the model, waiting on
commands, waiting on the TUI, and friction in the prompt, the CLI and
upgrades. Every finding cites the code it rests on; the numbers were measured
on this tree.

## Findings

| ID | Finding | Where | Cost to the user | PRD |
| --- | --- | --- | --- | --- |
| F1 | The system prompt carries per-turn state (todo list, remaining budget, permission mode, auto-memory) although the provider request marks it as the stable cache prefix | `internal/runtime/prompt.go:150-170`, `:293-309`; `internal/model/anthropic.go:208-233` | Every `todo_write`, mode switch or budgeted turn re-writes the whole conversation into the prompt cache: slower first token, higher cost | 044 |
| F2 | Model retries ignore `Retry-After` and give up after 3 attempts spaced 100 ms and 200 ms apart; nothing tells the person a retry is happening | `internal/model/provider.go:176-195`, `anthropic.go:150-163`, `openai.go:245-257` | A 429 or 529 fails the turn in ~300 ms; long unattended runs die on a transient overload | 045 |
| F3 | Shell output capture copies the whole 1 MiB tail on every write once the log is full | `internal/runtime/shells.go:100-116` | Measured: 10 MiB of output in 4 KiB writes costs **9.1 s and 5.46 GB allocated** (`BenchmarkShellLog10MiB4K`, this PRD's appendix) | 046 |
| F4 | Bash results keep only the *head* of stdout/stderr; the end of a failing build or test run is dropped | `internal/sandbox/local.go:271-297` (head-capped buffer), `internal/runtime/tools.go:383-393` (head truncation) | The model re-runs the command with `> out.txt` to see the error summary: an extra turn and an extra full command run | 046 |
| F5 | Only `task`/`delegate` calls run concurrently; several `read`, `web_fetch`, `web_search` or read-only `bash` calls in one turn run one after another | `internal/runtime/loop.go:486-500`, `:1403-1406` | A turn that reads 6 files or fetches 3 pages pays the sum of the latencies instead of the max | 047 |
| F6 | A running foreground command shows nothing until it ends; the background dialog re-downloads the whole 1 MiB log every second | `internal/runtime/shells.go:130` (log never surfaced as events), `internal/tui/bgshells.go:57`, `:209` | "Is it hung?" — people press esc on healthy long builds; idle polling cost while the dialog is open | 048 |
| F7 | Resume and attach download the full transcript as `map[string]any` and render every entry synchronously before the first frame | `cmd/onlybash/cli_resume.go:83-95`, `internal/tui/app.go:323-326` | Time-to-first-frame grows with conversation length | 049 |
| F8 | `@` file mentions list the first 200 files of a lexical walk, ignore `.gitignore`, never refresh, and match by substring | `internal/tui/mention.go:198`, `:335-362` | In this repository the 200th file is under `evidence/`: nothing under `internal/` can be mentioned at all | 050 |
| F9 | Prompt history has no search, loads the whole unbounded `history.jsonl` on the UI path at start, and long prompts cannot be composed in `$EDITOR` | `internal/tui/input_history.go:33-59`, `app.go:322`; `$EDITOR` only in `memory.go:125` | People scroll ↑ through hundreds of entries; start-up slows as the file grows | 051 |
| F10 | A daemon from an older binary keeps serving after an upgrade by `install.sh`/package manager; only `onlybash status` mentions it | `internal/daemon/daemon.go:158-188`, `cmd/onlybash/cli_lifecycle.go:46-48` | New features "don't work" until the person discovers `onlybash restart` | 052 |
| F11 | No shell completion; a mistyped command word is sent to the model as a prompt; subcommand typos dump usage | `cmd/onlybash/cli.go:56-74`, `cli_mcp.go:114` | `onlybash statsu` starts a billable conversation; discoverability relies on `--help` | 053 |

## Principles

- **Minimal harness.** None of these PRDs adds workflow to the runtime or
  the prompt. 044 *moves* existing prompt text so it caches; 045 retries the
  same request; 047 changes scheduling, not tool semantics.
- **Measured, not assumed.** Each PRD names a benchmark or counting test and
  a numeric gate, and lands only if the gate passes (as PRD-038 was closed
  when its gate failed).
- **No behaviour removed.** Every key, command, setting, route and event
  stays; new events are additive and old clients ignore them.

## Order

| Wave | Theme | PRDs | Exit criterion |
| --- | --- | --- | --- |
| 1 | Waiting on the model | 044, 045 | Cache-read share ≥ 90 % of input tokens over a scripted 20-turn session with todos and a mode switch; a 429 with `Retry-After: 2` succeeds on retry and shows a countdown |
| 2 | Waiting on tools | 046, 047, 048 | `BenchmarkShellLog10MiB4K` ≤ 50 ms and ≤ 4 MiB allocated; tail of a failing command reaches the model; 6 parallel reads take ≤ 1.3× the slowest; running commands show a live tail |
| 3 | Waiting on the TUI | 049, 050, 051 | First frame of a 5,000-entry resume ≤ 150 ms; `@internal/tui/app.go` is offered in this repo; ctrl+r finds a 1,000-entry-old prompt |
| 4 | Getting started and staying current | 052, 053 | A stale daemon is detected on connect and replaced when idle; `onlybash completion bash` completes commands and session ids |

Waves are independent of each other; within a wave the PRDs can land in any
order.

## Appendix: F3 measurement

Recorded in [`evidence/169-shell-log-copy-cost.txt`](../../evidence/169-shell-log-copy-cost.txt).

`shellLog.Write` reproduced verbatim in a standalone benchmark (Go 1.27.4,
linux/amd64, loaded 8-core machine), writing 2,560 chunks of 4 KiB:

```
BenchmarkShellLog10MiB4K-8   1   9107208877 ns/op   5458640640 B/op   5073 allocs/op
```

Each write past 1 MiB allocates and copies a fresh 1 MiB slice
(`append([]byte(nil), l.buf[over:]...)`), so cost is O(output × limit / chunk).

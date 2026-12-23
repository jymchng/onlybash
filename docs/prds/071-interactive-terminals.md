# PRD-071: Interactive terminals for `bash`

Status: proposed; recommends the prompt line (part 1) now and not the tool (part 2) · Wave: — · Depends on: 046 and 048 (shell log), 060, 061 (sandbox) · Enables: —

Follows the row [054](054-other-harnesses-study.md) deferred. Earlier notes:
[Codex §3.6 and C5](../../research/codex/README.md).

## Recommendation

**Do not build the tool yet. Change one line of the `bash` description, after a trial shows it helps.**

- On Linux the agent can already do it. `script` gives a program a terminal and a named pipe lets later
  commands type into it. This was run through the local executor, with and without the sandbox (below).
- That way every typed line is a `bash` command, so the permission rules apply as they stand. A tool
  needs new rules, and they are the hard part of this PRD.
- Size is not the reason. A trial build added 16 KB on Linux and 33 KB on Windows, with no new
  dependency and no cgo. The tool would add about 10% to the tool definitions of every request.
- What only the tool brings is Windows, and perhaps macOS. Neither was run for this PRD, and no issue
  asking for a terminal was found by title in this repository.

Build part 2 when one of these is true: people report such tasks on Windows or macOS; or the trial in
part 1 shows that models need the terminal and get the shell version wrong.

## Problem

1. A `bash` command's input is empty (`internal/sandbox/local.go`, `cmd.Stdin`). A program that asks a
   question reads end of file: Python's `input()` ends with `EOFError`.
2. Its output is a pipe. Programs that check for a terminal refuse to start or behave differently.
3. The description says only that such programs "cannot get input: pass flags that keep them
   non-interactive". It does not say what to do when there is no flag.

Many cases need no terminal. `printf 'y\nn\n' | git add -p` staged the first of two hunks as asked.

## What others do today

Read on 2026-12-23. Codex was read in source and Claude Code in its documents; neither was run.

**Codex** (rust-v0.180.0) has it, on by default (`unified_exec`, `unified_exec_tty` and
`write_stdin_approval` are all stable and enabled: [features][cx-features]).

| Part | Behaviour | Source |
| --- | --- | --- |
| Start | `exec_command` with `tty: true`. A command still running after `yield_time_ms` returns a session id | [shell_spec.rs][cx-spec] |
| Type | `write_stdin{session_id, chars, yield_time_ms, max_output_tokens}`. Empty `chars` only reads. A write waits 250 ms by default, 30 s at most | [shell_spec.rs][cx-spec] |
| Without `tty` | input is closed; only Ctrl-C (`\u0003`) is accepted, as an interrupt | [process_manager.rs][cx-pm] |
| Terminal | 80×24, `TERM=dumb`, `NO_COLOR=1`, `PAGER=cat` | [process.rs][cx-size], [process_manager.rs][cx-pm] |
| Limits | 64 processes, 1 MiB of output each | [mod.rs][cx-mod] |
| Approval | input is not reviewed while the terminal runs under the current permissions. It is reviewed when the terminal was started outside the sandbox, has extra grants, or the policy changed since | [stdin_approval.rs][cx-approval] |
| Hooks | typing does not run the pre-tool hook again | [write_stdin.rs][cx-write] |
| Windows | ConPTY, from build 17763; line feeds are turned into carriage returns | [psuedocon.rs][cx-conpty], [windows_input.rs][cx-wininput] |

Codex can leave typing unreviewed because its commands run in a sandbox by default. OnlyBash's sandbox
is off by default, so that rule cannot be copied.

**Claude Code** (changelog searched up to 2.1.356) documents no way to type into a running command.

- Its [tools reference][cc-tools] lists no such tool and no terminal option for Bash.
- 2.1.84 added a notice when a background command seems stuck on a prompt, and 2.1.81 made Claude suggest
  `!` mode for interactive commands ([changelog][cc-changelog]).
- The [request for a PTY][cc-issue] has been open since October 2025.
- Anthropic's [API bash tool][cc-api] lists "No interactive commands" as a limitation.

## What already works

Run on Linux (util-linux 2.41.5) through `sandbox.Local` and through the confined executor of PRD-060,
with the same results.

One answer:

```sh
printf 'yes\n' | script -qec 'read x; tty; echo got:$x' /dev/null    # /dev/pts/0, got:yes
```

A conversation. The first command is started with `run_in_background`; the others are ordinary calls:

```sh
rm -f in; mkfifo in; exec script -qfc 'TERM=dumb exec python3 -q' /dev/null <> in
printf 'x=41\nprint(x+1)\n' > in     # shell_output then shows 42
printf '\003' > in                   # Ctrl-C: KeyboardInterrupt, and the prompt again
```

`kill_shell` ended `script`, and Python with it (checked without the sandbox).

Its limits:

- The model has to know it, and has to sleep before it reads.
- The window size is 0×0 unless the command sets it with `stty`.
- `TERM=dumb` matters. With `TERM=linux`, Python 3 redrew the line for every key, and three typed lines
  became several kilobytes of escape codes.
- `script` may be missing from a minimal image. macOS has another `script`, with other arguments; it was
  not tried. Git for Windows was not checked.

## Goal

An agent that meets a program which needs a terminal or an answer gets through it, without a new way
around the permission rules.

## Non-goals

- A terminal emulator, or full-screen programs (editors, `top`). The model gets the text stream.
- Passwords and tokens. What the model types is in the transcript and at the provider.
- A person typing into the agent's shell from the TUI, and attaching to a terminal.
- Terminals that survive a daemon restart. Background shells do not either.

## Design

### Part 1 (recommended): one line of the description

In `bashDescription` (`internal/runtime/descriptions.go`), on Linux only:

> - Interactive programs (editors, pagers, prompts, git rebase -i) cannot get input: pass flags that keep
>   them non-interactive, or pipe the answers in. One that insists on a terminal gets it from
>   script -qec 'cmd' /dev/null.

This adds about 100 bytes, or 25 tokens. It changes the cached prefix once, at the upgrade.

First try it: five tasks (an installer that asks, `git add -p`, a Python prompt, a program that refuses a
pipe, a debugger), with the old line and the new one, on two models. Keep the new line only if more
tasks end well. If models fail only at the conversation, try adding the named pipe before part 2.

### Part 2 (designed, not recommended yet): a terminal of its own

| Step | Call |
| --- | --- |
| Start | `bash{command, tty: true}`: runs in the background and returns a `shell_id`. Refused where background commands are off |
| Type | `shell_input{shell_id, input, wait_ms}`: writes `input` as it is, waits (100 to 30,000 ms, default 1,000) or until the shell ends, and returns what was printed since, with `next_offset` |
| Read | `shell_output`, unchanged |
| End | `kill_shell`, or `\u0004` or `exit` typed |

One new tool, not an argument on `shell_output`: that tool only reads, runs in parallel with others and
needs no permission. Typing is none of these.

Both `tty` and `shell_input` are registered only when a new setting is on. With it off, requests
stay byte-identical (as in PRD-061).

**Executor.** `ExecRequest` gains `TTY func(io.Writer)`, called with the terminal's input once the command
runs. Only `Local` supports it. Docker answers that it does not.

| System | Terminal | From |
| --- | --- | --- |
| Linux | `/dev/ptmx`, `TIOCSPTLCK`, `TIOCGPTN`, `/dev/pts/N` | `golang.org/x/sys/unix` |
| macOS | `/dev/ptmx`, `TIOCPTYGRANT`, `TIOCPTYUNLK`, `TIOCPTYGNAME` | the same; the last one needs an `unsafe` pointer to 128 bytes |
| Windows | `CreatePseudoConsole` and `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE` | `golang.org/x/sys/windows` |

`golang.org/x/sys` v0.48.0 is already a direct dependency, so nothing is added. `creack/pty` is only
named by a dependency's `go.mod`; no package of it is built. On Unix the child starts with `Setsid` and `Setctty`. On Windows
`syscall.SysProcAttr` has no field for the attribute list, so the process must be created by hand; `os/exec`
cannot do it.

The window is 80×24 and `TERM` is `dumb`. The log keeps the raw bytes, and `ansiEscape` strips the
escapes from what `shell_input` returns. `shell_output` must do the same for these shells.

**Limits.** 8 terminals per session; 64 KiB per `input`; 16 KiB returned per call, the 1 MiB log and the
24 hours of any background shell. A session that ends does what it does to its other shells.

**Ending.** `kill_shell` kills the process group and closes the terminal, which hangs up what is left. In
the trial, a job that an interactive shell had put in its own group, and that ignores the hang-up,
survived. On Linux the implementation must also kill the other groups of the session (`/proc/*/stat`,
field 6). On macOS this stays a documented limit unless a way is found.

### Permission rules (part 2)

Typing into a shell is running a command. Typing into a program is not, and OnlyBash cannot tell which
program is reading. So:

| Mode | Start with `tty` | Type |
| --- | --- | --- |
| plan | refused | refused |
| manual, acceptEdits | as any command, but never through the read-only shortcut | asks, showing the command and the text; "don't ask again" covers this shell only |
| dontAsk | as any command | refused unless a rule allows `shell_input` |
| auto | as any command | runs, unless `commandDangerous` matches the text |
| bypass | runs | runs; bypass never asks |

- The read-only shortcut must not apply to typed text: `ls` in a REPL is not `ls`.
- Deny and ask rules for `Bash(...)` are matched against each typed line too. This is a help and not a
  boundary: text can be split over two calls, or mean something else to the program.
- Hooks: `shell_input` runs `PreToolUse` under its own name. Codex skips this; a hook that guards commands
  would then miss what is typed.
- The description tells the model never to type a password and to ask the user to run that command.

The shell version has a gap of the same kind today. With `Bash(rm:*)` denied and `Bash(printf:*)`
allowed, `printf 'rm -rf x\n' > in` is allowed. Auto mode does catch it: `commandDangerous` is true for
`printf 'rm -rf ~\n' > in`.

### Sandbox (part 2)

- The terminal is opened by the server and handed over as the command's three streams, so it works inside
  the sandbox (run on Linux). `TIOCSTI` stays refused by the filter.
- A shell keeps the sandbox it started with. If the mode has become stricter since, `shell_input` is
  refused and the answer says to start a new one.
- With `sandbox.autoAllow`, typing into a confined shell follows the rule for commands there. Typing into
  a shell that was approved to run outside asks every time, except in bypass: the approval of PRD-061
  covers one call, and typing would stretch it.
- In a read-only sandbox (plan mode) there is no terminal.

### Windows (part 2)

ConPTY needs Windows 10 build 17763. Older systems get an error that says so. Line feeds in `input` are
sent as carriage returns. `kill_shell` keeps using `taskkill /T`, and closing the console ends the rest.
ConPTY redraws the screen, so its output has escapes even with `TERM=dumb`; how readable it is after
stripping is unknown. The trial code was compiled and never run. Do not ship it without a test on a Windows
runner.

## Cost

Measured with a trial of part 2 on commit 31e0c9c (amd64, `-trimpath`, `-ldflags "-s -w"`). The trial had no setting, no per-mode table and no session-wide
kill, so the real one is somewhat larger. It is not kept.

| | Today | Trial | Added |
| --- | --- | --- | --- |
| Linux binary (budget 19,700,000) | 18,604,192 | 18,620,576 | 16,384 |
| macOS binary | 18,893,184 | 18,914,016 | 20,832 |
| Windows binary | 19,055,616 | 19,089,408 | 33,792 |
| Tools, with shells on | 7 | 8 | 1 |
| Tool definitions, bytes of JSON | 7,490 | 8,265 | 775 (10%), about 190 tokens at 4 bytes each |
| Code, without tests | | | about 300 lines in new files, 111 of them for Windows |

The lasting cost is not in the table: three terminal implementations, two of them on systems the project
does not develop on, and a second set of permission rules.

Part 1 costs about 25 tokens and no code beyond the text.

## Alternatives

- **The whole of part 2 now.** Codex shows it works. But there is no request for it here, and its rules
  are new ground while the shell version needs none.
- **Part 2 on Linux only.** It adds convenience exactly where `script` already works.
- **Input without a terminal** (a pipe kept open, no `tty`). Simpler and the same everywhere, but programs
  that check for a terminal still refuse, and the permission rules are as hard.
- **`input` on `shell_output`.** It saves a tool name, about 100 tokens, and makes a reading tool write.
- **`creack/pty`.** A new dependency to save about 125 lines (Linux and macOS).
- **Do nothing.** Defensible. Part 1 is so small that a trial is worth more than the argument.

## Compatibility

Part 1 changes prompt text. Part 2 is off unless set; no stored data or API changes, apart from a `tty`
flag on a shell in `/v1/shells`.

## Tests

For part 2, if it is built. None needs the network.

| ID | Test | Where |
| --- | --- | --- |
| S71-1 | `read x; echo got:$x` with typed input; exit code kept; `tty` and `stty size` say 80×24 | `internal/sandbox` (Linux, macOS) |
| S71-2 | the same inside the sandbox, by namespace and by Landlock | `internal/sandbox` (Linux) |
| S71-3 | `\u0003` interrupts, `\u0004` ends input | `internal/sandbox` |
| S71-4 | kill ends the shell, its jobs in other groups and one that ignores the hang-up; a child that keeps the terminal does not delay the end | `internal/sandbox` |
| S71-5 | ConPTY: `set /p x=` answered, exit code kept | `internal/sandbox` (Windows runner) |
| S71-6 | setting off: requests are byte-identical to before | `internal/runtime` |
| S71-7 | the permission table, one case per cell; `ls` typed in manual mode asks; a deny rule matches a typed line | `internal/runtime` |
| S71-8 | an unsandboxed shell asks for every input; a stricter mode refuses it | `internal/runtime` |
| S71-9 | another session's shell, an ended one and one without a terminal are refused with a reason; limits hold | `internal/runtime` |
| S71-10 | tool inventory (`testdata/inventory.golden`) | `internal/runtime` |

Part 1: the prompt tests that exist, and the trial above.

## Acceptance

- Part 1: the trial is written down with its numbers, and the line is kept or dropped by them.
- Part 2: a reason from the list under Recommendation is met first; then S71-1 to S71-10 pass, the binary
  stays under its budget, and it was run once by hand on macOS and Windows.

## Rollout

Part 1 in an ordinary release. Part 2, if built: off by default for a release, Linux and macOS first,
Windows when S71-5 runs.

[cx-features]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/features/src/lib.rs
[cx-spec]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/core/src/tools/handlers/shell_spec.rs
[cx-pm]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/core/src/unified_exec/process_manager.rs
[cx-mod]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/core/src/unified_exec/mod.rs
[cx-size]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/utils/pty/src/process.rs
[cx-approval]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/core/src/unified_exec/stdin_approval.rs
[cx-write]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/core/src/tools/handlers/unified_exec/write_stdin.rs
[cx-conpty]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/utils/pty/src/win/psuedocon.rs
[cx-wininput]: https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/utils/pty/src/windows_input.rs
[cc-tools]: https://code.claude.com/docs/en/tools-reference
[cc-changelog]: https://github.com/anthropics/claude-code/blob/main/CHANGELOG.md
[cc-issue]: https://github.com/anthropics/claude-code/issues/9881
[cc-api]: https://platform.claude.com/docs/en/agents-and-tools/tool-use/bash-tool

# PRD-060: OS sandbox for the local executor

Status: implemented · Wave: 1 · Depends on: — · Enables: 061 (escalation)

Research: [Codex study](../../research/codex/README.md) (sections 3.1, 5, C1a), [Claude Code
study](../../research/claude-code-features/README.md) (section 3.3). Codex source read at `rust-v0.179.0`. "Measured" below
means a throwaway Go program on Linux 6.18 amd64, Landlock ABI 7, no root, no cgo.

## Problem

1. **The default executor confines nothing.** `Local.Exec` starts the shell directly (`internal/sandbox/local.go:93`). A command
   can write anywhere the user can, reach any host and signal the daemon; `SECURITY.md` says so. Docker needs an image and a
   daemon.
2. **Limits are accepted and ignored.** `NewLocal` (`local.go:43`) reads only `Workspace`, `AllowedEnv` and `AllowHostFS`.
   `Network: false`, `CPULimit`, `MemoryLimit` and `PidsLimit` do nothing, although `docs/EXTENDING.md:82` says an executor must
   refuse what it cannot enforce. An API agent created with `memory_limit: "512m"` on the local executor is told nothing.
3. **The settings sheet is wrong.** It shows "Sandbox network" as `on` when unset (`internal/tui/infosheet.go:317`). The default
   is off (`internal/config/config.go:126`), and the local executor ignores it.
4. **Two parts disagree about the network.** The executor's policy combines the agent's flag with `sandboxNetwork`
   (`internal/server/executor.go:677`), but the risk check reads only the agent's flag (`internal/runtime/tools_bash.go:71`,
   `parallel_tools.go:57`). With `sandboxNetwork: true`, auto mode still treats `curl` as forbidden network use.

## Goal

With one setting, the kernel limits what each shell command can write and reach. If a requested limit cannot be enforced, the
run does not start and says why. Without the setting, runs behave as today, and unenforced limits are visible.

## Non-goals

- Asking to run outside the sandbox, or fewer prompts (PRD-061).
- Filtering by domain, CPU/memory limits for local commands, macOS and Windows backends (see Later).
- Confining the daemon, MCP servers, hooks, web tools, the status line or commands the person types themselves.

## Design

### 1. Setting

```jsonc
"sandbox": {
  "mode": "workspace-write",          // off (default) | read-only | workspace-write
  "backend": "auto",                  // auto | landlock
  "protectGit": "hooks",              // hooks (default) | all
  "filesystem": {
    "allowWrite": ["~/.cache/go-build", "~/go/pkg/mod"],
    "denyWrite": [], "denyRead": ["~/.ssh"]
  }
}
```

- Network access keeps its existing switch: `sandboxNetwork`, or the agent's `sandbox.network`. No second one is added.
- `filesystem` names follow Claude Code's. Its `sandbox` object was accepted and ignored at first
  (`internal/config/claudecode.go:52`), and **an upgrade must not switch a sandbox on**: an object without `mode` stays ignored
  and listed by `onlybash config`. With `mode`, unknown keys are errors. Since card #393 `"enabled": true` in it
  does turn this sandbox on: whoever wrote it asked for one ([configuration.md](../configuration.md#command-sandbox)).
- Read per run from **user and managed settings only**, as `remoteHosts` is. A project's files cannot loosen or enable it;
  `onlybash config` says so if one tries. A managed `mode` cannot be lowered by the user.
- Applies to `local` runs, subagents and `run --local`. Bypass mode removes prompts, not the sandbox. Docker ignores it.

### 2. Policy, computed by the daemon

| Path | read-only | workspace-write |
| --- | --- | --- |
| Workspace, added folders (`--add-dir`, `additionalDirectories`), `allowWrite` | read | write |
| `/tmp`, `$TMPDIR` if passed to the command, `/dev` | write | write |
| Protected paths, `denyWrite` | read | read |
| `denyRead`, OnlyBash's folder but for what commands need | hidden | hidden |
| Everything else | read | read |

The most specific path wins. Symlinks are resolved first.

Protected in each writable root:

- `.git/hooks` and `.git/config` (`protectGit: "hooks"`), or all of `.git` (`"all"`; then `git add` and `git commit` fail in the
  sandbox).
- `.onlybash`, except `.onlybash/worktrees`. It holds permission rules. If it is missing it is created empty, because a missing
  path cannot be protected.
- OnlyBash's home and data directories when they lie inside a writable root, for example when the workspace is `$HOME`.

**Git worktrees.** Subagents work in `.onlybash/worktrees/*` (`internal/server/worktree.go:26`), whose `.git` is a file pointing
into the main repository, so commits need that repository's `.git` writable. The model can edit that file, so it is trusted only
if the target is `<common>/worktrees/<name>` **and** its own `gitdir` file points back to this checkout. Then `<common>` becomes
writable with the same protection. Otherwise nothing is added.

### 3. Backends

The executor starts `/proc/self/exe __sandbox-exec` (a hidden subcommand registered like `__complete`,
`cmd/onlybash/cli_complete.go:53`). It reads the policy as JSON from an inherited file descriptor, restricts itself on a locked
OS thread, then execs the shell. Any set-up failure exits before the command runs, with a message on a second descriptor, so it
is never confused with the command's own exit code. It becomes `ErrUnavailable`.

**`auto`: namespaces, Landlock and seccomp.**

1. Start with `CLONE_NEWUSER|NEWNS|NEWIPC`, plus `NEWNET` when network is off; ids mapped to themselves; `CAP_SYS_ADMIN` as an
   ambient capability, else exec loses it before the mounts.
2. Make mounts private; bind each writable root onto itself; set `/` read-only recursively (`mount_setattr`); clear read-only on
   the writable roots.
3. Bind each `.git` onto itself, then the protected paths read-only. Hide files with `/dev/null` and folders with an empty
   directory.
4. Return to the working directory, drop all capabilities, set `no_new_privs`.
5. Landlock with the same writable roots, and signal and abstract-socket scoping where the kernel has it (ABI 6).
6. Seccomp returns `EPERM` for `mount`-family calls, `unshare`, `setns`, `ptrace`, `process_vm_*`, `bpf`, `keyctl` and
   `io_uring_*`. With network off also `connect`, `bind`, `listen`, `accept*`, `sendto`, `sendmmsg`, and `socket` for anything
   but `AF_UNIX`. Other architectures and x32 are refused.

**Network on** needs more care: a local socket can lead out of the sandbox (Docker, the user's service manager, tmux, OnlyBash's
control sockets). Every socket path in `/proc/net/unix` outside the workspace is masked with `/dev/null`, and OnlyBash's socket
folder is hidden. Paths the user cannot open are skipped. Requires Landlock ABI 6.

**`landlock`** is for machines without unprivileged user namespaces. It limits writes and network, but cannot make part of a
writable tree read-only or hide files. Choosing it by name accepts that `.git` and `.onlybash` are **not** protected. It
requires ABI 3 and refuses `protectGit: "all"`, `denyWrite`, `denyRead` and network on. `auto` never falls back to it.

Measured: writes outside refused, commits work, `.git` could not be renamed, Docker socket reachable outside and not inside
while HTTP to a local server worked. Start-up added about 6 to 11 ms per command with a tiny binary; the spike did not include
every step above.

### 4. Fail closed

Before the first sandboxed command of a policy shape, the daemon runs the helper as a **probe**: it tries a write outside, a
write to a protected path and, with network off, a socket. If any succeeds, or set-up fails, `executorFor` returns an error and
the task fails with the reason, for example "this system does not allow unprivileged user namespaces", and the choices: allow
them, set `sandbox.backend` to `"landlock"` (naming what is lost), use Docker, or turn the sandbox off. Success is cached for
the daemon's life. An agent that sets `cpu_limit`, `memory_limit` or `pids_limit` itself is refused while the sandbox is on.

### 5. File tools

`write`, `edit` and `read` run inside the daemon (`internal/runtime/tools_files.go:173`, `:244`), so the kernel does not limit
them. They check the same policy on the resolved path, otherwise `write` could create `.git/hooks/pre-commit`. Writes go through
`os.Root`, so a symlink swapped in by a background command cannot redirect them outside.

### 6. Reporting ignored limits (applies with the sandbox off)

- `sandbox.Unenforced(policy)` lists what the local executor does not enforce. It never fails a run.
- A limit **set on the agent** (`cpu_limit`, `memory_limit`, `pids_limit`) emits one `sandbox.unenforced` event per task, and
  creating such an agent returns a `warnings` list. The server's built-in defaults (`2` CPUs, `2g`, `config.go:105`) do not, or
  every run would warn.
- `onlybash doctor`, `onlybash config` and the settings sheet show the state: `Sandbox: off` · `Network: not restricted (local
  executor)`. With Docker or the sandbox: `off` or `on`, default off. This fixes problem 3.
- The effective network value goes into `runtime.Config` and both risk checks use it. This fixes problem 4.
- `docs/EXTENDING.md` is corrected to "refuse or report".

**Trying it:** `onlybash sandbox [--mode M] -- CMD…` runs one command under the policy in the current folder and returns its
exit code. `doctor` prints backend, Landlock ABI and probe result.

### 7. Files

New in `internal/sandbox/`: `policy.go`, `confine_linux.go`, `helper_linux.go`, `seccomp_linux_{amd64,arm64}.go`,
`confine_other.go`. `NewLocal` stays unconfined (hooks, PRD-058, use it); a new constructor adds the sandbox. Changed:
`internal/server/{executor,executor_mode}.go` (added folders must be known before `executorFor`),
`internal/config/{settings,claudecode}.go`, `internal/runtime/{tools_files,tools_bash,parallel_tools}.go`,
`internal/tui/infosheet.go`, `cmd/onlybash/`. Only `golang.org/x/sys`, already in `go.mod`.

## Alternatives

- **Require `bwrap`.** One more thing to install; Go can make the kernel calls.
- **Landlock only.** Cannot protect `.git/hooks`. Codex has deprecated it.
- **Make unenforced limits an error by default.** Breaks every existing local run: network is off by default.

## Compatibility

Off by default. No existing setting changes meaning. Added: one event, one response field, one setting, two subcommands.
`sandboxNetwork: true` now also relaxes auto mode's text check for local runs, as it was meant to. Expected friction once
enabled: build caches need `allowWrite`; `git config`, and commands that write it such as `git push -u`, fail; with network off,
so do servers on localhost and any use of `ssh-agent` or `gpg-agent`.

## Security

- **`.git` gap.** Protecting only hooks and config, as Claude Code documents, is not enough by itself: `.git` can be renamed and
  replaced. Binding `.git` onto itself closes this (measured: "Device or resource busy"), so the limitation applies only to the
  `landlock` backend. **A second gap remains:** a command can create `.git/commondir`, which makes Git read config and hooks
  from another folder (measured). Git run later outside the sandbox, by the person or the daemon, would use them. **A third:** a
  command can create `.git/rebase-merge`, an unfinished rebase whose `git-rebase-todo` holds `exec` lines; the person's
  `git rebase --continue` runs them (measured). `rebase-apply`, the older form, holds patches to apply (not tried). `protectGit: "all"` closes both. Placeholders do not:
  an empty `commondir` stops Git, one holding `.` makes it ignore `core.worktree`, and an empty `rebase-merge` or `rebase-apply`
  makes it report a rebase and refuse to start one.
- **Linked worktrees** have the same gaps (measured on Linux 6.18, Git 2.47). From a worktree a command can create `commondir` in
  the main `.git`, and `rebase-merge` there, in its own folder and in the other worktrees'. The table below lists what is closed.
- **Other checkouts of the repository** (card #174). Each was tried in the sandbox on Linux 6.18 with Git 2.47: a command plants
  something, then Git runs outside.

  | What a command plants | Then runs it | Now |
  |---|---|---|
  | `commondir` or `gitdir` of another linked worktree, from a worktree or the main checkout | `git status` there | closed |
  | a missing `config.worktree`, in the main folder or a worktree's; also before `git sparse-checkout` turns that file on | `git status` | closed: created empty |
  | config of another checkout's submodule, from a worktree or the main checkout | `git status` there | closed: all of its `modules` is read-only |
  | config or `.git` file of a submodule in the workspace | `git status` in the outer repository | open: `git submodule update` rewrites that config each time (`core.worktree`), and fails when it cannot |
  | `commondir` in the main `.git` or in a submodule's folder | `git status` | open: a missing name cannot be protected |
  | `rebase-merge`, in any of these folders | `git rebase --continue` | open: the same. Another worktree's folder cannot be read-only as a whole, because `git gc` locks its `HEAD` |
  | `rebase-apply` | `git am --skip` applies its patches to the checkout | open: the same |
  | the folder of a submodule that is not checked out | `git submodule update` | open: that command has to write it |
  | the `.git` file of a worktree inside the workspace | `git status` there | open: protecting it stops `git worktree remove` |
  | config of a repository inside the workspace | Git in it | open: protecting it stops `rm -rf` and `git remote add` in a clone a command made |
  | a new repository, added to the outer index | `git status` in the outer repository | open: the same |
  | config of a repository two folders below an `allowWrite` folder | Git in it | open: needs a walk before every command |

  A worktree whose
  checkout commands can write, or whose checkout is gone, is left alone, so that they can remove or prune it.
  Cost, in system calls per command: 853 instead of 845 without linked worktrees, and about 55 more for each protected one.
- The workspace stays writable, so a command can still plant code that someone runs later (a Makefile, a test). The sandbox
  limits a command, not trust in its output.
- Reads are allowed by default, so secrets on disk can reach the model unless listed in `denyRead`.
- Sockets created after a command starts are not masked. Before ABI 6, commands can signal the user's other processes. `doctor`
  reports both.

## Later

**macOS** (`/usr/bin/sandbox-exec` with a generated profile): there is no Mac here or in CI, so a profile would be untested;
until then the setting is refused there. Also: a domain allowlist proxy; a PID namespace; cgroup limits; per-project settings.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S60-1 | Policy: precedence, symlinks, worktree with and without a valid back link, workspace equal to `$HOME` | `internal/sandbox/policy_test.go` (all platforms) |
| S60-2 K | Write in and out of the workspace, `/tmp`, `allowWrite`, `denyWrite`, `denyRead`; read-only mode | `internal/sandbox/confine_linux_test.go` |
| S60-3 K | Commit works; hooks, config and renaming `.git` fail; `all` blocks `git add`; commit in a worktree | same |
| S60-4 K | Network off: a local TCP listener and a Unix socket are unreachable. Network on: TCP works, the socket is masked | same |
| S60-5 K | Cannot signal the test process (ABI 6), read its environment or gain a capability; timeout kills the whole group; exit codes and output unchanged | same |
| S60-6 | Seccomp programs for amd64 and arm64 run through a small BPF interpreter: expected verdict per call | `internal/sandbox/seccomp_test.go` |
| S60-7 | Unavailable backend, failed probe, `landlock` with `denyRead`: construction error, command never runs | `internal/sandbox/confine_linux_test.go` (fake probe) |
| S60-8 | `sandbox` without `mode` stays ignored; project files cannot set it; managed mode wins | `internal/config/settings_test.go` |
| S60-9 K | `write` and `edit` refuse protected paths and a swapped symlink | `internal/runtime/tools_files_test.go` |
| S60-10 | Agent limits: one event, no failure; defaults: no event. `sandboxNetwork: true`: auto mode allows `curl` | `internal/server/executor_test.go` |
| S60-11 | Settings sheet and `config` for local, Docker and sandboxed | `internal/tui/infosheet_test.go`, `cmd/onlybash` |

**K** needs kernel support. These tests re-exec the test binary as the helper through `TestMain`, use only local listeners and
`t.TempDir()`, and call `t.Skip` with the missing feature named ("unprivileged user namespaces disabled", "Landlock ABI 2, need
3"). CI is Ubuntu only and, from general knowledge, recent Ubuntu restricts these namespaces, so K tests could silently all
skip. One CI step therefore enables them on the runner and sets `ONLYBASH_TEST_REQUIRE_SANDBOX=1`, which turns skips into
failures.

**Platforms.** Linux amd64 with kernel 6.18: mechanism tried in the spike. **Untested:** other kernels, inside Docker, WSL2, and
arm64 hardware (its filter is checked by S60-6); there the probe decides. Other architectures, macOS and Windows: not supported,
refused with a message.

## Acceptance

- S60-1 to S60-11 pass under `-race`, with K tests run and not skipped in CI.
- Live run with `workspace-write`: the agent edits, builds and commits; a write to `~/x` and `curl` fail. Same prompts with the
  setting absent: unchanged. Captures in `evidence/`.
- linux, darwin and windows build; `scripts/binary-size.sh --check` passes. Cost per command is recorded with the real binary;
  target under 25 ms.

## Rollout

Two PRs: (1) reporting and the two defect fixes (section 6), which stands alone; (2) the sandbox. Update `SECURITY.md`,
`docs/DECISIONS.md` (ADR-006), `docs/EXTENDING.md`, `docs/configuration.md`, `docs/api.md`.

## Implementation notes

Shipped: sections 1 to 6, `onlybash sandbox`, the doctor and config rows, and the CI step. Captures: `evidence/08-sandbox-live-run.txt`.

**Measured** on Linux 6.18 amd64, 2 CPUs shared with other work, with the release-style binary as helper, 200 commands: 11.7 and
19.7 ms per confined command in two runs, against 1.6 and 1.1 ms unconfined. The first command of a policy also pays for the probe.

**Different from the design**

- *Narrower.* Only `/dev/null`, `zero`, `full`, `random`, `urandom`, `tty`, `ptmx`, `pts` and `shm` are writable, not all of `/dev`.
  Seccomp also refuses new namespaces through `clone`, `clone3` (`ENOSYS`, so libc falls back), terminal injection (`TIOCSTI`,
  `TIOCLINUX`), `pidfd_getfd` and, with network off, Unix datagram sockets.
- *Wider.* `sendto` without an address is allowed, because `send()` is that call; the socket it needs cannot be connected.
- *Refused rather than guessed.* Symbolic links inside writable folders used as rule paths, missing `denyWrite`/`denyRead` paths in
  writable folders, and a writable folder inside a hidden one.
- Folders between a writable root and a protected path are bound onto themselves too, so none can be renamed away.
- A worktree's `.git` file, `commondir` and `gitdir` are read-only. Missing `.git/hooks`, `.git/config` and
  `config.worktree` are created empty.
- The policy is worked out again for every command, so a repository made by one command is protected from the next. The probe's
  success is cached per resolved policy.
- File tools open paths with `openat2` and no symbolic links instead of `os.Root`: their rules cover more than one root.
- `landlock` also refuses a policy where OnlyBash's own folder lies in a writable root, since it could not protect it.
- While the sandbox is on, project settings also cannot set `sandboxNetwork: true` or the `env` variables that choose the network,
  OnlyBash's folders, the managed settings file or `TMPDIR`. A settings file that cannot be parsed but mentions `"sandbox"` stops runs.
- The seccomp filters are data in one file, `seccomp.go`, built everywhere so that S60-6 runs on every platform. S60-8 is in
  `internal/config/sandbox_test.go`, S60-9 and the sandboxed runs in `internal/server/sandbox_test.go`.

- Card #467 adds the setting `filesystem.ask` (`path`, `access`, `reason`, `yesLasts`): paths that are closed until the
  person allows them, after Claude Code. See [Paths that commands ask for](../configuration.md#ask-paths).
- Since December 2026 the usual places of logins (`~/.ssh`, `~/.aws` …) are hidden too, unless `filesystem.allowRead` or
  `credentials.preset: "none"` opens them (`internal/sandbox/logins.go`). A hidden folder can keep a few visible files: they are
  opened before it is covered and mounted into the cover, so other names in it cannot be listed.
- Since December 2026 hosts can be allowed one by one while the network is not on. The helper turns on the loopback device of the
  command's own network namespace, listens there and hands the socket to the daemon, which serves an HTTP proxy on it
  (`internal/sandbox/hosts.go`). A third system call filter lets such a command use its own network, but no Unix socket.

**Not done**

- `run --local` uses the sandbox in its code, but no command reaches that code: the CLI has no `--local` flag for `run`, before or
  after this change.

**Known gaps**, besides those under Security

- `git init` leaves its hooks unprotected until that command ends.
- With network on, a socket bound by a relative path is not hidden.
- A workspace that is a subfolder of a repository cannot commit. Git creates lock files directly in `.git`, so all of it would have
  to be writable, and a command could then create `commondir` or `rebase-merge`, which make a later Git run its code. Missing names
  cannot be protected, and placeholders break Git. Start OnlyBash at the repository root instead. A command that seems denied there
  says so in its result (`sandbox.git`), decided from the policy and the workspace, not from the command.
- `allowWrite` keeps the hooks, config, `modules` and worktree pointers of a repository it names, lies in, or holds in a direct
  subfolder read-only. Repositories deeper down are not looked for, because the policy is worked out before every command. An added
  Each one found costs mounts: with 100 of them a command took 80 ms instead of 25 (shared 2-CPU machine). An added
  folder (`--add-dir`) is checked for being or lying in a Git folder, not for repositories in its subfolders.
- A command cannot signal processes an earlier command left in the background.
- A project `env` value loaded while the sandbox was off stays in the daemon's environment: restart the daemon after turning it on.
- Tried only on the kernel above. The CI step has not run yet; the network-on tests need Landlock ABI 6 there.

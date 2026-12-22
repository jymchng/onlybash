# OpenAI Codex CLI — study for OnlyBash

Date: 2026-12-22. OnlyBash studied at `3c1a45e` (v0.8.140 + unreleased).

## 1. What it is, version, sources

Codex is OpenAI's open-source coding agent: a Rust workspace (`codex-rs`) with
a TUI, a headless `codex exec`, and an app-server that other clients drive.
Licence: Apache-2.0 (`LICENSE`).

* **Version studied:** `rust-v0.179.0` (2026-12-17, the newest stable release),
  commit `def35dcf1e9d26e96d542cbe87d9db15d088cb6b`. 0.180.0 was still in alpha
  (alpha.26 on 2026-12-22) and was not studied.
* **Source paths** below are relative to `codex-rs/` at that commit
  (<https://github.com/openai/codex/tree/rust-v0.179.0/codex-rs>).
* **Docs** (`developers.openai.com/codex/*` now redirects to
  `learn.chatgpt.com/docs/*`), read as Markdown on 2026-12-22:
  [approvals & security](https://learn.chatgpt.com/docs/agent-approvals-security.md),
  [permissions](https://learn.chatgpt.com/docs/permissions.md),
  [auto-review](https://learn.chatgpt.com/docs/sandboxing/auto-review.md),
  [rules](https://learn.chatgpt.com/docs/agent-configuration/rules.md),
  [hooks](https://learn.chatgpt.com/docs/hooks.md),
  [non-interactive](https://learn.chatgpt.com/docs/non-interactive-mode.md),
  [commands](https://learn.chatgpt.com/docs/developer-commands.md?surface=cli),
  [config reference](https://learn.chatgpt.com/docs/config-file/config-reference.md),
  [advanced config](https://learn.chatgpt.com/docs/config-file/config-advanced.md).
* **Release notes:** GitHub releases API, 0.142 to 0.179. One API page failed,
  so 0.158–0.166 were not read.

Markers: **[V]** verified, I read the code or the official page.
**[R]** reported, stated by OpenAI's release notes but not checked in code.
**[T]** tested here with a throwaway spike. No Codex binary was run.

## 2. Distinctive features

Table stakes OnlyBash already has (resume, fork, goals, side questions,
worktrees, structured output, background agents, MCP, skills) are left out.

| Feature | Summary | Status in 0.179 |
| --- | --- | --- |
| OS sandbox around every command | bubblewrap + seccomp (Linux), Seatbelt (macOS), restricted token/MXC (Windows) | stable [V] |
| Sandbox-driven approvals | Inside the sandbox nothing asks; the model requests escalation per command | stable [V] |
| Permission profiles | Named, inheritable filesystem + network policies | beta [V] |
| Network proxy | Local HTTP/SOCKS5 proxy with domain rules, optional TLS interception | experimental, off by default [V] |
| Exec policy rules | Starlark `prefix_rule` files with inline tests | preview [V] |
| Auto-review ("Guardian") | A second model answers approval prompts | stable, opt-in in the CLI [V] |
| Hooks | 14 lifecycle events, hash-based trust | stable [V] |
| Unified exec | PTY sessions the model can type into | stable [V] |
| Rollout budget | One token budget shared by the whole agent tree | under development, off [V] |
| Review mode | `/review`, `codex review` with structured findings | stable [V] |
| `apply_patch` | Grammar-constrained patch tool | stable [V] |
| Model-chosen context reset | `new_context`, `get_context_remaining` | experimental; config reference says "not currently available" [V] |
| `clock.sleep` | Model pauses up to 12 h, new input wakes it | stable flag [V] |
| `codex queue` | Queue a message to a session from a script | stable [V] |

**Ghost commits / undo are gone.** The `undo` feature is `Stage::Removed`
(`features/src/lib.rs:1316`), and `ghost_snapshot` config is kept only so old
files parse (`config/src/config_toml.rs:542`). By tag, the code is present in
0.120.0 and absent in 0.130.0 [V]. I found no stated reason. See 3.9.

**Landlock is no longer Codex's filesystem sandbox.** `use_legacy_landlock` is
deprecated and is rejected for filesystem-restricted policies, "because it
cannot isolate app-server Unix sockets" (`linux-sandbox/README.md`) [V].

## 3. Mechanics

### 3.1 Linux sandbox [V]

Source: `linux-sandbox/README.md`, `src/bwrap.rs`, `src/seccomp.rs`.

* The CLI re-executes itself as `codex-linux-sandbox`. That helper builds the
  filesystem view with `bwrap`, then installs seccomp in-process, then execs.
* It uses the first `bwrap` on `PATH` outside the current directory, else a
  bundled binary with a startup warning.
* Filesystem: `--ro-bind / /`, then `--bind` for each writable root, then
  `--ro-bind` again for protected paths. More specific entries win.
* Protected inside every writable root: `.git` (and the directory a `gitdir:`
  pointer resolves to), `.agents`, `.codex`, `.aws`. A missing or symlinked
  protected path is blocked by mounting `/dev/null` over it.
* Namespaces: user and PID always, network when network is off. `/proc` is
  remounted.
* Default writable roots: the workspace, `/tmp` and `$TMPDIR`; extra ones via
  `sandbox_workspace_write.writable_roots`.
* Seccomp: default allow, matches return `EPERM`.
  * Network off: denies `connect`, `accept*`, `bind`, `listen`, `sendto`,
    `sendmmsg`, `recvmmsg`, `get/setsockopt` and similar; `socket` and
    `socketpair` only for `AF_UNIX`. `recvfrom` stays allowed so tools that use
    socketpairs for child processes keep working.
  * Also denied then: `ptrace`, `process_vm_readv/writev`, `request_key`.
  * Always denied when a filter is installed: `io_uring_*`, which could
    otherwise create sockets without `socket()`. x32 syscall numbers are
    covered as well.
  * Network on but files restricted: only `AF_VSOCK` and `io_uring` are denied.
* Children see `CODEX_SANDBOX_NETWORK_DISABLED=1` (`core/src/spawn.rs`).
* In containers that block namespaces, the docs say to rely on the container
  and run with `danger-full-access`.

**macOS** [V]: `/usr/bin/sandbox-exec -p <profile>` with an absolute path so
`PATH` cannot substitute it. The profile starts from `(deny default)`; writable
roots become `file-write*` subpath rules with `require-not` for protected
paths. `CODEX_SANDBOX=seatbelt` is set.

### 3.2 How sandbox and approvals interact [V]

Source: `core/src/tools/orchestrator.rs`, `core/src/exec_policy.rs:868`,
`core/src/tools/handlers/shell_spec.rs`, `sandboxing/src/violation.rs`.

1. Rules are evaluated first: `forbidden` > `prompt` > `allow`.
2. An unmatched command in `on-request` mode with a restricted sandbox runs
   **without a prompt**. The sandbox is the safety mechanism. Commands flagged
   dangerous still prompt.
3. The shell tool has per-call fields:
   * `sandbox_permissions`: `use_default` or `require_escalated`
     (`with_additional_permissions` is behind an unfinished flag);
   * `justification`: the question shown to the user;
   * `prefix_rule`: a reusable prefix the user may accept, for example
     `["git","pull"]`. A list of banned prefixes (shells, interpreters, `env`,
     bare `git`, `npm run`, …) is never offered.
4. A command allowed by a rule runs **outside** the sandbox.
5. Denial is inferred, not observed. Non-zero exit plus one of "operation not
   permitted", "permission denied", "read-only file system", "seccomp",
   "sandbox", "landlock", "failed to write file"; or exit 128+SIGSYS. The code
   calls this a heuristic.
6. After a denial, `on-request` and `never` return the output to the model,
   except for network prompts. Where a retry is offered, 0.179 requires a
   separate approval for the unsandboxed run (release note #67933).

### 3.3 Rules [V]

`~/.codex/rules/*.rules` and, in trusted projects, `<repo>/.codex/rules/`:

```starlark
prefix_rule(pattern=["gh","pr",["view","list"]], decision="prompt",
            justification="…", match=["gh pr view 1"], not_match=["gh pr create"])
```

* `match`/`not_match` are checked when the file loads.
* "Allow always" in the TUI appends to `rules/default.rules`.
* `bash -lc "a && b"` is split only when it consists of plain words and
  `&& || ; |`. Anything with redirection, expansion or control flow is treated
  as one opaque command.
* `codex execpolicy check --rules F -- cmd` prints `matchedRules` and
  `decision` as JSON.

### 3.4 Auto-review [V]

Source: docs page above, `prompts/templates/guardian/`,
`ext/guardian-reviewer/src/{assessment,circuit_breaker}.rs`.

* `approvals_reviewer = "auto_review"`; the CLI default is `"user"`.
* It only sees actions that would have prompted. It never widens the sandbox.
* Input: the exact action plus a short transcript of user messages, visible
  assistant text and tool calls/results. Hidden reasoning is excluded. The
  reviewer can run read-only checks.
* Trust split: only user/developer messages, `AGENTS.md` and answers to user
  questions can authorise. Tool output is evidence, never authorisation.
* Output: `risk_level` (low/medium/high/critical), `user_authorization`
  (unknown/low/medium/high), `outcome` (allow/deny), `rationale`.
* Policy: critical is denied; high needs sufficient authorisation.
* Fails closed: timeout, error or unparsable output means the action does not
  run. A timeout is reported separately from a denial.
* Circuit breaker: 3 consecutive denials, or 10 in the last 50 reviews, end the
  turn.
* `/approve` lets the person authorise one retry of one of the last 10 denials.

### 3.5 Hooks [V]

Source: hooks docs page, `hooks/src/`, `hooks/schema/generated/`.

* Events: `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`,
  `PostCompact`, `UserPromptSubmit`, `SubagentStart`, `SubagentStop`, `Stop`,
  `SessionStart`, `SessionEnd`, `Interrupt`, `PreModelRequest`,
  `PostModelRequest`.
* File: `hooks.json` at system, user or trusted-project level, in Claude Code's
  shape: `{"hooks":{Event:[{"matcher":regex,"hooks":[{"type":"command",…}]}]}}`.
* stdin is one JSON object: `session_id`, `transcript_path`, `cwd`,
  `hook_event_name`, `model`, `permission_mode`, plus event fields
  (`tool_name`, `tool_use_id`, `tool_input`, `tool_response`, …).
* Decisions: exit 2 with a reason on stderr blocks; or JSON
  `permissionDecision: "deny"`, or `"allow"` with `updatedInput` to rewrite.
  `PermissionRequest` returns `decision.behavior` allow/deny; any deny wins.
  `Stop` with `decision:"block"` continues the turn with `reason` as a prompt.
* Defaults: 600 s timeout; `SessionEnd` and `Interrupt` 1 s, at most 3 s.
  Matching hooks run concurrently. `async: true` hooks cannot block; at most 8
  run at once.
* **Failure is open by default**: an erroring `PreToolUse` hook lets the call
  run. `onFailure: "block"` was added in 0.173 [R].
* **Trust:** each non-managed hook is keyed by a hash of its definition. New or
  changed hooks are skipped until reviewed in `/hooks`.
* Output above about 2,500 tokens is written to a file and replaced by a
  head-and-tail preview.
* Docs call hooks "a useful guardrail, not a complete enforcement boundary".

`notify = ["prog", …]` is the older mechanism: on `agent-turn-complete` the
program gets one JSON argument with `type`, `thread-id`, `turn-id`, `cwd`,
`input-messages`, `last-assistant-message` (`hooks/src/legacy_notify.rs`).
It is ignored in project config.

### 3.6 Unified exec [V]

Source: `core/src/unified_exec/mod.rs`, `core/src/tools/handlers/shell_spec.rs`.

* `exec_command{cmd, workdir, tty, yield_time_ms, max_output_tokens, shell,
  login}` returns output, or a `session_id` if still running after the yield
  (default 10 s, range 250 ms–30 s).
* `write_stdin{session_id, chars, yield_time_ms}`: empty `chars` polls (5 s–5
  min); otherwise writes, then waits 250 ms by default.
* `tty: true` allocates a PTY; otherwise plain pipes.
* Limits: 64 processes, 1 MiB retained output each, 10,000 output tokens per
  call.
* Typing into a terminal can need its own approval when the terminal was
  launched with more permission than the current policy allows
  (`stdin_approval.rs`). An approval never changes a running process's sandbox.

### 3.7 Rollout budget [V]

Source: `core/src/rollout_budget.rs`, config reference.

* `features.rollout_budget`: `limit_tokens`, `reminder_at_remaining_tokens`,
  `sampling_token_weight`, `prefill_token_weight` (non-cached input).
* One account per agent tree. Every thread posts usage under one lock. When the
  limit is passed, a shared gate refuses new work in every thread; the
  in-flight response is still billed.
* Each thread is told once per crossed threshold how much remains.

### 3.8 Review, patch, history [V]

* `codex review --uncommitted | --base B | --commit SHA | PROMPT`. A separate
  thread with web search and goals disabled, optionally `review_model`. Output:
  `findings[]{title, body, confidence_score, priority 0–3, code_location}`,
  `overall_correctness`, `overall_explanation`, `overall_confidence_score`.
* `apply_patch` is a freeform tool constrained by a Lark grammar
  (`core/assets/tools/apply_patch.lark`): `*** Begin Patch`, Add/Delete/Update
  File, optional Move, `@@` context.
* Rollouts are JSONL under `~/.codex/sessions`, starting with a session-meta
  line. Zstandard compression of cold files exists but its flag is
  `UnderDevelopment`.

### 3.9 Removed: ghost commits [V, tag `rust-v0.100.0`]

`utils/git/src/ghost_commits.rs` snapshotted the working tree as an unreferenced
commit and restored it with `git restore`, then deleted untracked files created
since. It skipped untracked files over 10 MiB, untracked directories with 200 or
more files, and well-known dependency directories, and it never deleted those.

## 4. Gap table

| Feature | OnlyBash today | Verdict |
| --- | --- | --- |
| Filesystem isolation of commands | None in the default executor: plain `exec.CommandContext` (`internal/sandbox/local.go:93`). `SECURITY.md` says so. Docker isolates fully but needs an image and daemon | **Gap** |
| Network off | Docker only (`internal/sandbox/docker.go:175`). `NewLocal` accepts `Policy.Network` and never reads it; CPU, memory and PID limits are ignored too; it uses only the workspace, `AllowedEnv` (`local.go:51`) and `AllowHostFS` (`local.go:228`) | **Gap and contract breach**: `docs/EXTENDING.md` requires an error for an unenforceable field |
| Risk detection in auto mode | Substring lists: `destructivePatterns` (`internal/runtime/tools.go:433`), `writesOutside` (`:490`) | Weak: any script or interpreter bypasses it |
| Plan mode | Allow-list of read-only programs (`internal/runtime/permissions.go:476`) | A read-only sandbox would be stronger and allow more |
| Per-command escalation | None; `bash` takes command, timeout, background, description (`internal/runtime/tools_bash.go:19`) | **Gap** |
| Command rules | `Bash(prefix *)` allow/ask/deny (`internal/runtime/permission_rules.go`), per-segment | Has it. Missing only a test command |
| Approval by a model | Only an external MCP tool, `--permission-prompt-tool` (`permissions.go:626`) | **Gap** |
| Hooks | None: "no hooks" (`internal/envvar/registry.go:268`), `hooks` key ignored (`internal/config/claudecode.go:45`) | **Gap** |
| PTY / typing into a shell | None. Stdin is a fixed string (`local.go:96`); tools are `shell_output` and `kill_shell` only | **Gap** |
| Tree-wide budget | Children are `Unlimited` (`internal/server/delegator.go:285`) and I found no code adding their usage to the parent's meter | **Gap**: a cost cap does not cover subagents |
| Review mode | None; reachable through a skill plus `--json-schema` | Skill, not runtime |
| Model-driven context control | `transcript` tool | Has it, and it goes further |
| File undo | `/rewind` leaves files alone (`internal/tui/rewind_cmd.go:26`) | Gap, but Codex dropped its version |
| Queue to a session | `send_message`, control socket | Has it |

Side finding: the settings sheet shows "Sandbox network" as on when unset
(`internal/tui/infosheet.go:317`), but the default is off
(`internal/config/config.go:127`), and the local executor ignores it anyway.

## 5. Can OnlyBash sandbox in pure Go?

Yes on Linux. I built a throwaway Go program with `CGO_ENABLED=0` and only
`golang.org/x/sys`, already a direct dependency (`go.mod`). It re-executes
itself as a helper, restricts itself, then execs `/bin/sh -c`. Source:
`/data/workspace/study-src/codex/spike/` (outside the repository).

Host: Linux 6.18, amd64, unprivileged user, Landlock ABI 7, no `bwrap`
installed. Results [T]:

| Check | Landlock + seccomp | Namespaces + Landlock + seccomp |
| --- | --- | --- |
| Write in workspace and `/tmp` | works | works |
| Write to `$HOME` | denied | denied |
| Write or rename `.git` | **allowed** | denied |
| `curl` | fails | fails |
| Connect to the Docker socket | denied | denied |
| Read another process's environment | denied | denied |
| Signal an outside process | denied (needs signal scoping) | denied (needs signal scoping) |
| Start-up cost per command (100 runs) | 6.2 ms | 10.6 ms |

The two costs were measured before Landlock was added to the namespace variant
and before signal scoping; plain `sh -c true` was 0.6 ms.

What the spike taught:

* **Landlock cannot carve a read-only hole** in a writable tree; its rules only
  add rights. Protecting `.git` needs mounts.
* **Mount order:** make `/` private; bind each writable root onto itself; set
  `/` read-only with `mount_setattr(AT_RECURSIVE)`; clear read-only on the
  writable roots; bind protected paths and set them read-only.
* The helper needs `AmbientCaps: CAP_SYS_ADMIN`, or exec drops the capability
  before it can mount. Clear it before the final exec.
* **Signals:** without `LANDLOCK_SCOPE_SIGNAL` (ABI 6+) a sandboxed command
  could signal other processes of the user, which would include the daemon.
* **Protecting only `.git/hooks` and `.git/config` is not enough.** Commits then
  work, but `.git` itself can be renamed and replaced. Protecting all of `.git`
  blocks `git add` and `git commit`.
  Later test: binding `.git` onto itself first makes the rename fail ("Device or
  resource busy") while commits still work. A command can still create
  `.git/commondir`, which redirects Git's config and hooks elsewhere. See PRD-060.
* **Caches matter:** `go run` failed until `TMPDIR` and `GOCACHE` pointed at
  writable paths. Writable roots must include `$TMPDIR`, and users need an
  easy way to add caches.
* With network **on**, seccomp no longer blocks `connect`, so a user in the
  `docker` group could escape through the Docker socket. Only the namespace
  variant could mask it. Later test: masking the paths in `/proc/net/unix`
  blocked the Docker socket while TCP to a local server worked.

Not tested: arm64 (needs its own syscall numbers), older kernels, distributions
that restrict unprivileged user namespaces, running inside Docker, and macOS.
On macOS the counterpart is running `/usr/bin/sandbox-exec` with a generated
profile, which needs no cgo.

## 6. Ranked candidates

### C1. OS sandbox for the local executor, with per-command escalation (L; two PRDs, M each)

**Value.** Auto mode stops relying on substring matching, and most prompts in
manual mode become unnecessary, because the kernel limits what a command can
do. It also makes `sandboxNetwork: false` true.

**Fit.** Pure infrastructure: limits live in the sandbox, no workflow. Opt-in.

**1a. The sandbox (M).**

```jsonc
"sandbox": {
  "mode": "off",              // off | read-only | workspace-write
  "network": false,
  "writableRoots": ["~/.cache/go-build"],
  "protectedPaths": [".git", ".onlybash"],
  "backend": "auto"           // auto | namespace | landlock | seatbelt
}
```

* The name `sandbox` is also a Claude Code key that OnlyBash currently ignores
  (`internal/config/claudecode.go:52`). Check its shape before choosing it.
* Hidden subcommand `onlybash __sandbox-exec`, dispatched like `__complete`
  (`cmd/onlybash/cli_complete.go:53`), reading its policy from an inherited fd
  rather than argv.
* `auto` picks namespace, then Landlock. If a requested guarantee cannot be met
  (for example protected paths under Landlock), construction **fails** with the
  reason. The user can accept less by emptying `protectedPaths`.
* The project's own settings file must not be able to loosen this.
* `onlybash doctor` reports the backend and what it enforces.
  `onlybash sandbox -- CMD` runs one command under the policy.
* Files: new `internal/sandbox/{policy,helper_linux,seccomp_linux,seatbelt_darwin,confine_other}.go`,
  `local.go`, `sandbox.go`; `internal/server/executor.go:674`,
  `executor_mode.go`; `internal/config/settings.go`; `cmd/onlybash`; docs and
  `SECURITY.md`.

**1b. Approvals that use it (M, after 1a).**

* `bash` gains `escalate` (bool) and `justification`, present in the schema
  **only** when a sandbox is active.
* In `permit()`: a sandboxed, non-escalated command skips the prompt in manual
  and accept-edits modes. Explicit `ask` and `deny` rules still apply.
  Escalation asks, and auto mode sends it to the approval path.
* Plan mode runs any command in a read-only sandbox.
* The result carries `sandbox: {mode, likely_denied}` from the 3.2 heuristic.
  The model decides what to do; the runtime never retries by itself.
* Unlike Codex, keep allow rules inside the sandbox, so existing `Bash(...)`
  allow rules do not silently become escapes.
* Files: `internal/runtime/{tools_bash,permissions,parallel_tools,descriptions}.go`,
  `internal/sandbox/sandbox.go` (`ExecRequest.Escalated`), TUI prompt text.

**Risks.** Breaking builds that write to caches, sockets or `.git`; false
confidence (MCP servers, web tools and the daemon stay outside the sandbox);
kernel variety. `.git` read-only means every commit escalates, so whether it is
protected by default is an owner decision.

**Tests, no network.** Re-exec the test binary as the helper from `TestMain`.
Table: write in/out, rename of a protected path, `connect` to a local listener
and to a Unix socket, signalling the parent, reading its environment. Skip with
a reason where the kernel lacks support, and require at least one CI job where
nothing skips. Permission logic is testable with a fake executor.

### C2. Hooks (M)

**Value.** Formatters, secret scanners, audit logs, notifications and custom
approval policy without patching OnlyBash. It also covers `notify`.

**Fit.** The workflow belongs to the user's script, not to the runtime.

* Read Claude Code's `hooks` settings key, which OnlyBash already accepts and
  ignores; Codex uses the same shape, so scripts port both ways.
* First version: `PreToolUse`, `PermissionRequest`, `PostToolUse`,
  `UserPromptSubmit`, `Stop`, `SessionStart`, `SessionEnd`; command handlers
  only.
* Take from Codex: hash-based trust for project hooks, `onFailure: "block"`,
  the output cap with a spill file, and short limits on exit hooks.
* Order in `permit()`: deny rules, then `PreToolUse`, then the mode, then
  `PermissionRequest` before asking. A hook can never override a deny rule.
  A rewritten command goes through the rules again.
* Bound `Stop` continuations and count them against the budget.
* Files: new `internal/hooks/`; `internal/runtime/{loop,permissions,runtime}.go`;
  `internal/config/{settings,claudecode}.go`; `internal/server/extensions.go`;
  a `/hooks` sheet.
* **Risks.** Arbitrary code from a repository, hence trust; latency; fail-open
  surprises. On a shared server, project hooks must stay disabled as project
  settings are today (`internal/server/extensions.go:26`).
* **Tests.** Shell-script fixtures with the fake provider: block, rewrite,
  timeout, bad JSON, changed hash, stop loop.
* Another agent is studying Claude Code. Merge the two proposals.

### C3. Shared budget for an agent tree (S)

**Value.** Closes a real hole: `--max-budget-usd 5` does not limit what
subagents spend.

**Fit.** It is a budget, and only exists if the user set one.

* When a root task has an explicit token or cost limit, create one shared
  account. Each child keeps its own meter and also posts to the account. When
  it is exceeded, every member stops at its next turn boundary.
* No explicit root limit: nothing changes.
* Report remaining budget through the existing turn context
  (`internal/runtime/turn_context.go`).
* Files: `internal/runtime/meter.go`, `internal/server/{delegator,executor}.go`,
  `docs/configuration.md`.
* **Needs an owner decision.** The code records an owner's rule that a subagent
  never dies with "budget exceeded" (`internal/server/delegator.go:280`). This
  narrows it for runs with an explicit cap. A softer version only counts child
  spend and stops the *parent*.
* **Risks.** Races (post and check under one lock); resumed tasks must reload
  what was spent; spawned top-level sessions stay independent by design.
* **Tests.** Fake provider with fixed usage, two parallel children under
  `-race`, resume.

### C4. Auto-review: a model answers approval prompts (M)

**Value.** Unattended runs can continue past an approval without bypass mode.

**Fit.** It is an approval backend. Off by default.

* Setting `permissions.reviewer: "user" | "model"`, optional `reviewerModel`
  and `reviewerPolicy` (file). User or managed settings only.
* Called in `ask()` where the MCP prompt tool is (`permissions.go:270`).
  `CheckGoal` (`internal/runtime/goal.go:32`) already shows the pattern: a
  separate completion over the transcript with a JSON verdict.
* Input separates trusted text (user messages, instruction files) from
  untrusted text (tool output). Output uses Codex's four fields.
* Fails closed on error, timeout or unreadable JSON. Stop the turn after 3
  consecutive denials or 10 in 50.
* Emit `approval.reviewed` with verdict, reason and cost; charge the run's
  meter.
* **Risks.** Prompt injection of the reviewer; cost and latency; users may take
  it for a security boundary. It is much safer after C1, so ship it second.
* **Tests.** Scripted provider: allow, deny, garbage, timeout, breaker, and
  injected text in tool output that must reach only the untrusted section. How
  well a model judges cannot be tested offline.

### C5. Interactive shells (M)

**Value.** The model can use debuggers, REPLs, `git add -p`, installers and
programs that need a terminal. Today they hang or refuse to start.

**Fit.** Extends the one general tool. The model still decides.

* `bash` gains `tty: true` (implies background, returns `shell_id`). New tool
  `shell_input{shell_id, text, wait_ms}` returns output since the write.
* Pure Go on Linux [T]: open `/dev/ptmx`, `TIOCSPTLCK`, `TIOCGPTN`, open
  `/dev/pts/N`, start with `Setsid` + `Setctty`. macOS needs different ioctls
  (`TIOCSPTLCK` does not exist there) and was not tried. Elsewhere return a
  clear error.
* **Permissions:** typing `rm -rf ~` into a shell must not avoid the rules. If
  the shell's program is itself a shell, check each input line as a command;
  otherwise ask in manual mode. Plan mode refuses.
* Files: new `internal/sandbox/pty_{linux,darwin,other}.go`; `sandbox.go`
  (optional interface `InteractiveExecutor`); `internal/runtime/{shells,tools_bash,tools}.go`;
  `/v1/shells` input route; tool inventory golden.
* **Risks.** Escape sequences in output (`ansiEscape` in `tools_bash.go` helps),
  secrets typed into logs, orphaned sessions.
* **Tests.** `sh -c 'read x; echo got:$x'`, `stty size`, kill, output cap.

**Suggested order:** C1a → C1b → C4 for the security line. C2, C3 and C5 are
independent. C3 is the cheapest.

## 7. Rejected or deferred

| Feature | Reason |
| --- | --- |
| Domain-filtering network proxy | Strong, but large: isolation, relay, DNS checks, TLS interception. Revisit after C1. Proxy variables alone would not enforce anything |
| Permission profiles | A naming layer over C1. Wait for demand |
| Starlark rules | New language and dependency; the existing rules cover it. A `permissions check` command with example tests would be a small follow-up |
| Ghost commits / undo | Codex removed it. Judge file restore on another product's evidence |
| Review mode | Prescribes a workflow. Ship it as a skill |
| `apply_patch` | OnlyBash deliberately edits through `bash`; the grammar is an OpenAI-specific tool type |
| `new_context`, context tools | The `transcript` tool covers it |
| `clock.sleep` | Background shells already notify the agent |
| Code mode (JavaScript tool orchestration) | Needs a JavaScript runtime; `bash` already composes tools |
| App-server protocol | OnlyBash has an HTTP API and event stream |
| Separate `notify` setting | Covered by C2 |

## 8. Not verified

* Runtime behaviour of Codex: nothing was executed, only read.
* Why undo was removed.
* Releases 0.158–0.166 and anything new in 0.180 alphas.
* Windows sandboxing was not studied beyond the docs.
* Effectiveness of auto-review. OpenAI links its own evaluation; not read.

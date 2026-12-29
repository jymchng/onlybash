# PRD-061: Asking to leave the sandbox

Status: implemented · Wave: 2 · Depends on: 060 · Enables: —

Research: [Codex study](../../research/codex/README.md) (section 3.2, C1b), [Claude Code
study](../../research/claude-code-features/README.md) (section 3.3).

## Problem

PRD-060 gives commands kernel-enforced limits. On its own that leaves two gaps.

1. **No way out for legitimate work.** `git push`, installing a package or writing a cache fails in the sandbox. The `bash`
   arguments are command, timeout, background and description (`internal/runtime/tools_bash.go:19-25`), so the model cannot ask
   for more. The person's only choice is to turn the sandbox off for everything.
2. **No benefit in prompts.** `permit` (`internal/runtime/permissions.go:188`) does not know about the sandbox. Manual mode
   still asks for `go test`, and auto mode still refuses by matching text (`commandSensitive`, `tools.go:465`) what the kernel
   would stop anyway. Plan mode allows only a fixed list of programs (`permissions.go:476`).

A failure inside the sandbox also looks like any other failure: "Permission denied" does not tell the model that a limit caused
it.

## Goal

The model can ask to run one command outside the sandbox. The person sees the command and the reason, and decides each time.
Optionally, commands that stay inside run without asking.

## Non-goals

- Automatic retry outside the sandbox. The runtime never does this.
- Granting single paths or hosts to one command (see Later).
- A model that answers the prompts.
- Any change when the sandbox is off or the executor is not `local`.

## Design

### 1. Asking

While a sandbox is active, the `bash` schema gains two arguments. Otherwise they are absent, so today's tool definition stays
byte-identical and prompt caches are unaffected.

| Argument | Meaning |
| --- | --- |
| `unsandboxed` (bool) | Run this command outside the sandbox. Needs approval |
| `justification` (string) | One sentence for the person. Required with `unsandboxed`, at most 300 characters |

The descriptions state what the sandbox allows (writable folders, network on or off) and what the arguments do. They prescribe
no procedure.

`ExecRequest` gains `Unsandboxed bool`. The confined executor then uses the plain path. The runtime sets it only after approval,
never from the raw arguments.

### 2. Deciding

`permit` gets a new class, `permEscalate`. Order:

1. A `deny` rule for `Bash` or `BashUnsandboxed` refuses, in every mode.
2. `sandbox.allowUnsandboxed: false` refuses (then the arguments are also left out of the schema). A managed value cannot be
   overridden.
3. An allow rule `BashUnsandboxed(…)` approves, except in plan mode.
4. Otherwise by mode:

| Mode | Result |
| --- | --- |
| manual, acceptEdits, auto | Ask the person |
| bypass, dontAsk | Refuse, without asking |
| plan | Refuse |
| any, with nobody to ask (`-p`, API) | `--permission-prompt-tool` or the approval queue if configured, else refuse |

- **`Bash(…)` allow rules do not apply.** They were written for prompts, not for leaving a sandbox. A `Bash` ask rule adds no
  second question.
- **Bypass mode refuses.** Bypass never asks (requirement P21) and the sandbox is a separate choice by the same person, so
  both hold: no prompt, and no way out. A `BashUnsandboxed(…)` allow rule still approves. Someone who wants neither turns the
  sandbox off.
- **Approval policy `never`** with nobody to ask makes the gate nil (`internal/server/executor.go:503-506`), so escalation is
  refused, not allowed.
- A refusal says what was refused and that the command may be run without `unsandboxed`, or the need reported to the person.

### 3. The rule matches one simple command

`BashUnsandboxed(git push *)` uses the same patterns as `Bash(…)`, with a stricter matcher: a command matches only if it is a
single simple command. Any unquoted or double-quoted `` ; & | < > ( ) $ ` `` or a newline means no match, so the person is
asked.

This cannot reuse today's allow matching. Checked while writing this PRD: `Bash(git push *)` allows `git push o; rm -rf ~` and
`git push $(rm -rf x)`, because `ruleMatches` tests the pattern against the whole command before splitting it
(`internal/runtime/permission_rules.go`, `commandMatches(spec, detail)`). That defect was fixed separately, before this PRD
(`allowRuleCovers` in `internal/runtime/command_split.go`); 061 keeps its stricter matcher.

### 4. The prompt

```
Run outside the sandbox
git push origin fix/parser

The agent says: Publish the branch; the sandbox has no network access.

❯ 1. Yes, this once
  2. Yes, and don't ask again for `git push` outside the sandbox this session
  3. No, and tell OnlyBash what to do differently (esc)
```

- The justification is labelled as the agent's words, on one line, with control characters removed, so it cannot imitate the
  prompt.
- Choice 2 stores a session key separate from ordinary `bash:` keys and uses the strict matcher. It is **not offered** for
  shells, interpreters and wrappers (`sh`, `bash`, `python`, `node`, `perl`, `ruby`, `env`, `sudo`, `xargs`, `eval`, `docker`,
  `make`, `npm run`), where a prefix would approve anything.
- An approval covers one call. A repeated or changed command asks again.
- Remote and API clients get the same text through the existing question and approval routes, with `action: "bash_unsandboxed"`.

### 5. Commands that stay inside

`sandbox.autoAllow` (bool, **default false**), so that upgrading from 060 does not make prompts disappear. When true and the
sandbox is active, for commands without `unsandboxed`:

- **manual, acceptEdits:** run without asking. `deny` and `ask` rules still apply, and commands matching `destructivePatterns`
  still ask: deleting the workspace is within the sandbox's limits.
- **auto:** the "writes outside" and "network" text checks are skipped, since the kernel enforces both. Destructive patterns are
  still refused.
- **plan:** any command may run, in a `read-only` sandbox with network off for that call (`ExecRequest.ReadOnly`). It can still
  write to `/tmp`.
- **dontAsk:** unchanged; it runs only what rules allow.

These cases need the namespace backend. With `backend: "landlock"`, `.onlybash` and `.git/hooks` are not protected, so
`autoAllow` is ignored there and `doctor` says so.

### 6. Telling the model

A failed command that ran in the sandbox gets one more result field:

```json
"sandbox": {"mode": "workspace-write", "network": false, "likely_denied": true}
```

`likely_denied` is a guess: a non-zero exit, plus "Read-only file system", "Operation not permitted", "Permission denied" or a
name-resolution or network-unreachable error in the output (or exit by `SIGSYS`). The field name says it is a guess, and nothing
in the runtime acts on it. Successful commands carry no extra field. A sandbox that fails to start remains an error (060).

### 7. Other parts

- **Parallel calls** (`internal/runtime/parallel_tools.go`): an unsandboxed call is a barrier and runs alone.
- **Background:** allowed. The shell list marks it "outside sandbox".
- **Subagents:** inherit the sandbox. Their requests reach the person as their other prompts do. A session grant applies only to
  the session that got it.
- **Hooks (058), if present:** a `PreToolUse` hook sees both arguments and may deny. A hook's `allow` does not approve an
  escalation. If a hook rewrites the command, the decision is made again on the new text.
- **Audit:** each decision emits `sandbox.escalation` with the command, justification, outcome and who decided (`person`,
  `rule`, `session`, `tool`, `queue`, `policy`).
- **TUI:** a command run outside is marked `outside sandbox` in the transcript.

### 8. Files

`internal/runtime/{tools_bash,permissions,permission_rules,parallel_tools,descriptions}.go`,
`internal/sandbox/{sandbox,local}.go`, `internal/server/executor.go`, `internal/config/settings.go`, `internal/tui` (label),
docs.

## Alternatives

- **Retry outside automatically after a denial, with a prompt.** Codex offers this in some modes. The detection is a guess, and
  a failed command may have done half its work; the model should decide what to repeat.
- **Let `Bash(…)` allow rules run outside,** as Codex's rules do. Existing rules would turn into escapes when the sandbox is
  enabled.
- **`autoAllow` on by default.** Convenient, but prompts would vanish on upgrade.
- **Commands that always run outside** (Claude Code's `excludedCommands`). `BashUnsandboxed(…)` rules cover it. (Revised in card #518: they count only when the agent asks to leave, so `sandbox.excludedCommands` was added.)

## Compatibility

Nothing changes with the sandbox off. With 060 enabled and 061 installed, the schema gains two arguments and failures gain a
field; prompts stay the same until `autoAllow` is set. New: two keys under `sandbox`, one rule name, one event. A build with
only 060 rejects the two new keys as unknown.

## Security

- The model writes both the command and the justification, possibly influenced by text it read. The person must judge the
  command; hence the label.
- An approved command has the person's full rights, and it may run files that a sandboxed command wrote earlier: an approved
  `make install` runs the workspace's Makefile. The docs say so; the prompt shows only the command.
- `autoAllow` is only as good as the sandbox. Its remaining gaps are listed in 060 (Security), notably `.git/commondir`;
  `protectGit: "all"` is recommended with it.

## Later

Extra paths or hosts for one command; suggesting an `allowWrite` entry after repeated denials of one path.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S61-1 | Schema: arguments present only with an active sandbox and `allowUnsandboxed`; otherwise byte-identical to today | `internal/runtime/tools_test.go`, inventory golden |
| S61-2 | Decision table: every mode × rule × someone or nobody to ask; `Bash(…)` allow never approves; deny always wins; policy `never` refuses | `internal/runtime/permissions_test.go` |
| S61-3 | Strict matcher: separators, substitution, newline, redirection and quotes; the two commands in section 3 do not match | `internal/runtime/permission_rules_test.go` |
| S61-4 | Session grant: separate from `bash:` keys, not offered for listed programs, not shared with another session | `internal/runtime/permissions_test.go` |
| S61-5 | The executor receives `Unsandboxed` only after approval; missing justification is an error | `internal/runtime/tools_bash_test.go` (fake executor) |
| S61-6 | `autoAllow`: manual runs without a prompt; ask rule and `rm -rf` still ask; off by default; ignored for `landlock` | same |
| S61-7 | Plan mode passes `ReadOnly`; escalation refused | same |
| S61-8 | `likely_denied` for each message; absent on success and with the sandbox off | same |
| S61-9 | Prompt text: label, control characters and newlines in the justification | `internal/runtime/permissions_test.go`, `internal/tui` |
| S61-10 | Unsandboxed call is a barrier among parallel reads | `internal/runtime/parallel_tools_test.go` |
| S61-11 K | Real sandbox: a write outside fails with `likely_denied`; the same call approved succeeds; plan mode cannot write the workspace | `internal/sandbox/confine_linux_test.go` |
| S61-12 | `sandbox.escalation` event for each kind of decision | `internal/server/executor_test.go` |

Only S61-11 needs kernel support. It skips with the missing feature named and, as in 060, fails instead when
`ONLYBASH_TEST_REQUIRE_SANDBOX=1`. All other tests use a fake executor and run everywhere. No test uses the internet.

**Platforms.** The same as 060: Linux amd64 is the only one the mechanism was tried on; other kernels, containers, WSL2 and
arm64 hardware are **untested**. On macOS and Windows the sandbox is refused, so nothing here is reachable there.

## Acceptance

- S61-1 to S61-12 pass under `-race`; S61-11 runs in CI, not skipped.
- Live run in manual mode with `autoAllow`: the agent edits and tests without a prompt, a push asks once and works after "Yes",
  and "No" stops it. The same in `-p` without a rule: refused, and the run continues. Captures in `evidence/`.
- With the sandbox off, recorded requests to the model are unchanged.

## Rollout

One PR after 060. Update `docs/configuration.md` (keys, rule), `docs/reference.md` (modes), `docs/api.md` (event, action),
`SECURITY.md`.

## Implementation notes

Shipped in `internal/runtime/escalate.go` (decision, strict matcher, prompt, `autoAllow`, result note), with small hooks in
the files of section 8. Differences from the text above, all towards asking more:

- **No session grant** (section 4, choice 2; S61-4). An approval is for one exact call, always. The prompt has two choices,
  and a test checks that "don't ask again" for an ordinary command does not reach outside. A `BashUnsandboxed(…)` rule is the
  standing approval. `decided_by` therefore has no `session`.
- **`--permission-prompt-tool` is not consulted** (section 2). It is a program, not a person, and tools written for Claude Code
  answer about ordinary commands. `-p` refuses unless a rule matches. `decided_by` has no `tool`; it has `hook`, and `none` for
  a prompt that failed.
- **`BashUnsandboxed` allow rules in `.onlybash/settings.local.json` are ignored,** as `sandbox` in a project's files is: with
  the `landlock` backend a command could write that file. User and managed settings and `--allowedTools` count.
- An ask rule or a hook's `ask` beats a `BashUnsandboxed` allow rule, so bypass and dontAsk refuse then.
- The matcher also rejects a backslash, any newline (quoted too) and an open quote. It applies to a bare `BashUnsandboxed` too.
- **Goal checks** never leave the sandbox, and in plan mode follow the ordinary plan rules: in a read-only sandbox a check that
  cannot write its build cache would count as failed.
- The read-only sandbox names the workspace as read-only, so one inside `/tmp` is not writable either.
- The prompt escapes control and invisible characters in the command, breaks words wider than the window, and says how many
  lines are not shown when the command is taller than it.
- A result from outside carries `"unsandboxed": true`; that is where the transcript's label comes from.
- An agent file's `disallowedTools` takes `BashUnsandboxed` and `BashUnsandboxed(…)`: they deny only what would leave the
  sandbox, while `Bash(…)` there covers both (added later, card #112).

Not done: the live run with a real model and its captures (Acceptance).

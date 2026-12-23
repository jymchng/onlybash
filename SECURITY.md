# Security policy

## Reporting a vulnerability

Email the maintainer privately (see the GitHub profile for `jymchng`) rather
than opening a public issue. Include reproduction steps and the affected
version. You will get an acknowledgement within 72 hours.

## Threat model

OnlyBash executes model-authored shell commands. The security boundary is the
**executor and the budget**, not the prompt:

* The default `local` executor runs a command in a per-session working directory
  and does not confine the command's own file paths: a shell command can read
  and write anything the daemon's user can. The working directory is confined to
  the workspace unless the agent allows host filesystem access or the session is
  in bypass permissions mode (which lifts that confinement too).
* With settings `sandbox.mode` the local executor's commands are confined by the
  Linux kernel (namespaces, Landlock, seccomp; PRD-060): writes only to the
  workspace, added folders and `/tmp`, no network unless allowed, and no access
  to OnlyBash's keys. If the sandbox cannot be enforced the run fails and no
  command starts. It is off by default. See "Command sandbox" in
  [docs/configuration.md](docs/configuration.md).
* A command leaves that sandbox only if a person approves that exact command, or
  wrote a `BashUnsandboxed(…)` rule for it (PRD-061). Bypass mode, hooks and
  `Bash(…)` rules do not. Judge the command, not the agent's reason: both may be
  influenced by text it read. An approved command has all your rights and may run
  files that sandboxed commands wrote.
* A settings file that cannot be read never counts as one without rules: no turn
  starts until it is corrected, in bypass mode too. A project's committed file can
  therefore stop turns in that project, but not loosen them. An unknown key is only
  reported, and the rest of the file applies. See "A settings file
  that cannot be read" in [docs/configuration.md](docs/configuration.md).
* The `docker` executor adds container isolation, resource limits and network
  control. Use it for untrusted tasks.
* Network access is off by default in Docker and in the command sandbox. The
  local executor without the sandbox does not restrict it.
* Children created through delegation receive their own scoped agent
  configuration; they do not inherit the parent's credentials.
* Every task state change is recorded as an event for audit.

### Settings that cannot be read

What each reader of the settings does when a file has a syntax error or a wrong
type, or cannot be opened. A command or the daemon does not start with such a
file; this is about a daemon that is already running.

| Setting | When it cannot be read |
| --- | --- |
| `permissions` | No turn, subagent or schedule starts. |
| `sandbox` | No command runs, unless the file can be parsed and has no `sandbox`. |
| `sandboxNetwork` (with the sandbox on) | No network. |
| `webTools`, `spawnSessions`, `acceptRemoteSpawn`, `subagentWorktrees` | Off, with a message once in a session. |
| `projectWorkspace` | A run for a project folder does not start. |
| `backgroundWake`, `fileSnapshots`, `agentDefinitions` | Off. |
| `autoMemoryEnabled`, `autoMemoryDirectory`, `instructionIndex` | Notes and index are not loaded. |
| `hooks` | Those of the file do not run, and the run says so. A broken managed file turns all hooks off. `--require-hooks` stops the run. |
| `mcpServers` and the approvals | No configured server starts. |
| `enabledPlugins` | A project's choices do not count; with a broken user or managed file no plugin is on. |
| `skillOverrides` | No skills are offered. |
| `agentModels`, `availableModels` for a subagent | The subagent keeps its parent's model. |
| `remoteHosts` | None is known. |
| `fabric.acceptSpawn` | Off, as by default. |
| `providers`, `model`, `modelPricing`, `env` | The daemon keeps what it read when it started. |
| `autoCompact…`, `compact…`, `maxOutputTokens`, `promptCaching`, `promptCacheTTL`, `repeatCallNotice`, `notifySpawner`, `theme`, `statusLine` | The default. They restrict nothing. |

### Known limitations

* `ONLYBASH_EXECUTOR=local` without `sandbox.mode` is process-level isolation only. A determined command
  can reach anything the server user can reach. Do not run untrusted agents with
  the local executor.
* The command sandbox limits a command, not trust in what it leaves behind: the
  workspace stays writable, so a command can plant code that someone runs later
  (a Makefile, a test, a script named by `core.hooksPath`). With
  `protectGit: "hooks"` it can also create `.git/commondir`, which makes a later
  Git outside the sandbox read another folder's config and hooks; `"all"` closes
  that. Submodules and nested repositories are not protected. Files are readable
  unless listed in `denyRead`. The daemon, MCP servers, and commands you type
  yourself are not confined.
* Bearer-token auth is the only built-in authentication. Put OnlyBash behind a real
  identity-aware proxy for multi-tenant deployments.
* Artifacts are references; the server does not provide access control on the
  underlying object store.

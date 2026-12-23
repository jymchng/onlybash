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
* The `docker` executor adds container isolation, resource limits and network
  control. Use it for untrusted tasks.
* Network access is off by default in Docker and in the command sandbox. The
  local executor without the sandbox does not restrict it.
* Children created through delegation receive their own scoped agent
  configuration; they do not inherit the parent's credentials.
* Every task state change is recorded as an event for audit.
* Text from outside (names of folders, files, branches, sessions, agents and
  tools, model text, command output, other clients' prompts, provider errors)
  cannot drive your terminal. Of escape sequences only colours and styles are
  drawn; cursor movement, titles, clipboard writes, other control characters
  and bidirectional overrides are dropped (`internal/termtext`). A permission
  prompt, the start header, session names and the window title write hidden
  characters out instead, as in `\u001b`. This holds for the terminal client and
  for every command that prints to a terminal. **Output to a pipe or a file is
  not changed**, `-p` included, because programs read it: `cat` of such a file
  can still act on your terminal.

### Known limitations

* Colours in model text and command output are kept, so such text can be drawn in
  the colour of the background. Permission prompts do not have this gap.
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

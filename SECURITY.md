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
  workspace, added folders and `/tmp`, connections only to hosts you allow, and no access
  to OnlyBash's keys or to `~/.ssh`, `~/.aws` and other usual places of logins. If the sandbox cannot be enforced the run fails and no
  command starts, except on a computer that has no sandbox (macOS, Windows, [some Linux
  systems](docs/configuration.md#where-the-sandbox-works)) with
  `failIfUnavailable: false`, which `"enabled": true` implies: there commands run open, and the
  conversation says so.
  `failIfUnavailable: true` refuses them there too. It is off by default. See "Command sandbox" in
  [docs/configuration.md](docs/configuration.md).
* A command leaves that sandbox only if a person approves that exact command, or
  wrote a `BashUnsandboxed(…)` rule for it (PRD-061). Bypass mode, hooks and
  `Bash(…)` rules do not. Judge the command, not the agent's reason: both may be
  influenced by text it read. An approved command has all your rights and may run
  files that sandboxed commands wrote.
* `rm` and `rmdir` on the home folder, the disk or the working folder need a
  person's yes each time, in bypass mode too; no rule or hook approves one, and
  with nobody to ask they are refused (PRD-075).
* A settings file that cannot be read never counts as one without rules: no turn
  starts until it is corrected, in bypass mode too. A project's committed file can
  therefore stop turns in that project, but not loosen them. An unknown key is only
  reported, and the rest of the file applies. See "A settings file
  that cannot be read" in [docs/configuration.md](docs/configuration.md).
* The `docker` executor adds container isolation, resource limits and network
  control. Use it for untrusted tasks.
* Network access is off by default in Docker. In the command sandbox commands reach
  only the hosts you allowed, through a proxy that checks the name a program asks for
  and not the encrypted traffic. The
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

### What counts as your yes

A cloned repository, a web page or file the agent reads, an MCP server and a subagent's
text can ask for anything. These do not give a yes:

* **A repository's files.** Before you trust the folder, its agents, the `allowed-tools`
  of its skills and the commands in them do not count. Its committed settings can only
  narrow what is allowed, choose among the providers you have set up, or change looks
  and defaults, also after your yes ([the
  list](docs/configuration.md#what-a-committed-file-may-set)). Hooks and MCP servers
  need an approval of their own, for exactly what you were shown; a change needs a new
  one. Your trust is for the repository, not for one state of it: after a `git pull`
  its skills and agents count as they are then.
  The commands and screens that take such a decision refuse when a command, a hook or an
  MCP server that OnlyBash runs has started them; they ask the daemon too (not on macOS).
* **A folder added with `--add-dir`.** Its skills follow the trust of that folder, not
  that of the project.
* **A hook.** It can refuse more than your rules do, never less: its yes does not lift a
  `deny` or `ask` rule, and does not approve a dangerous removal, a command outside the
  sandbox, a read of OnlyBash's stored keys, or a change to what you approved. In plan
  mode it does not allow an edit or a command that is known to change something; [any
  other command](docs/configuration.md#plan-mode) runs with it. A call that a hook changed is checked again. It cannot turn on bypass
  mode. Within these limits a hook that says yes to everything is as good as your yes
  to everything.
* **An earlier moment.** A call that a hook put off is checked by the rules and the mode
  at the time it is made. What a hook allowed for a conversation ends when the
  conversation goes on in another folder.
* **Text.** Auto mode's judge takes only what you typed as your word: no tool output, no
  message of another agent, no summary; piped input is marked as text that may not be
  yours. It is a model all the same and can be wrong: use a `deny` rule or the sandbox
  for what must never happen.
  A program that the agent, a hook or an MCP server starts is told apart from you when it
  uses OnlyBash's daemon: what it sends is not your word, and in your conversations it
  answers no question and loosens no mode. Limits: on macOS this rests on a variable in the
  program's environment, which it can remove; on Linux a sender that cannot be made out is
  refused while anything the agent started runs. A program outside the sandbox can also have
  something else start it (cron, a system service, a terminal of yours), and can write the
  files that you can. [The sandbox](docs/configuration.md#command-sandbox) prevents that.

A stored client secret of an MCP server belongs to the address and the sign-in settings
it was stored with; another entry of the same name does not get it. It is sent over
https or to this machine only, and no redirect is followed. A sign-in is used only for
the server it was made with.

### Where your keys are kept and sent

Checked in CI with a marked value in each place, and a search through all that OnlyBash
writes, sends and shows (`TestSecretsStayWhereTheyBelong`):

| Secret | Kept in | Sent to |
| --- | --- | --- |
| Provider key: in the settings, a variable, `apiKeyHelper`, `onlybash auth login` | where you put it; the last one in `~/.onlybash/auth.json`; what a helper prints, only in memory | that provider |
| MCP server: headers, `env`, a key in its address | your settings | that server |
| MCP sign-in (OAuth) | `~/.onlybash/mcp-auth.json` | that server; the refresh token to its sign-in server |
| Plugin option marked `sensitive` | `~/.onlybash/plugins/options.json` | the plugin's own servers and hooks |
| Your OnlyBash account | `~/.onlybash/auth.json` | `onlybash.uvwx.ai`, to renew it |
| Token of a remote host; headers of the telemetry collector | where you put it | that host; the collector |
| What `--mcp-config` and `--settings` say | the list of turns, `~/.onlybash/daemon/state.json` or your PostgreSQL, until the conversation is deleted | that server; for `env`, the hooks, MCP servers and commands of the conversation |
| Variables of the terminal | nowhere | every MCP server, unless `ONLYBASH_MCP_ALLOWLIST_ENV=1`; [commands without those that look like a secret](docs/configuration.md#what-commands-see-of-your-environment) |

Error messages, `config get`, `mcp list` and `mcp get`, `doctor`, the logs, crash logs and the API
do not have them. The files are readable by you alone. Three things to know:

* **What you type, and what a command prints, is the conversation.** It goes to the model
  provider and to your hooks, and stays in `~/.onlybash` until you
  [take it out](docs/configuration.md#a-secret-got-into-a-conversation).
* [File snapshots](docs/configuration.md#file-snapshots) hold copies of the project's
  files that git does not ignore, a `.env` too.
* An MCP server, a hook or a plugin can print or pass on what it was given.

### What holds in every run

With `--bare`, with any `--setting-sources`, in subagents and in schedules, the
managed permission rules, mode limits, sandbox and switches apply. Hooks do not
run with `--bare`, managed ones included: a hook is a guardrail, not a limit, so
put what must always hold in the managed `deny` rules. Every run goes through a
server that applies them; the command line has no way to run a task without one.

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
| `disableSkillShellExecution` | No command in a skill runs. |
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

Some values of the managed settings that cannot be read count as the restrictive value instead, and the rest of the file applies:
[Managed values that cannot be read](docs/configuration.md#managed-values-that-cannot-be-read).

### Known limitations

* Colours in model text and command output are kept, so such text can be drawn in
  the colour of the background. Permission prompts do not have this gap.
* `ONLYBASH_EXECUTOR=local` without `sandbox.mode` is process-level isolation only. A determined command
  can reach anything the server user can reach. Do not run untrusted agents with
  the local executor.
* The command sandbox limits a command, not trust in what it leaves behind: the
  workspace stays writable, so a command can plant code that someone runs later
  (a Makefile, a test, a script named by `core.hooksPath`). With
  `protectGit: "hooks"` it can also create files in `.git` that make a later Git
  outside the sandbox run its code; `"all"` closes that:
  * `.git/commondir` makes Git read another folder's config and hooks. A plain
    `git status` is enough.
  * `.git/rebase-merge` or `.git/rebase-apply` is an unfinished rebase.
    `git rebase --continue` runs the commands listed in the first and applies
    the patches in the second. If
    `git status` reports a rebase you did not start, use `git rebase --quit`.
  * **Linked worktrees** share this. A command in one can do both to the main
    checkout and leave a rebase in any worktree. The `commondir`,
    `config.worktree` and submodules of the *other* worktrees are read-only,
    except for a worktree whose checkout the command can write anyway: there it
    can redirect the checkout's `.git` file.
  * A folder in `allowWrite` that is, holds or lies in a repository's Git folder
    keeps that repository's hooks and config read-only, but the gaps above apply
    to it too. Repositories deeper than its direct subfolders are not looked for.
* A sandboxed session in a **subfolder** of a repository cannot commit. Git
  creates its lock files directly in `.git`, so all of it would have to be
  writable, which would open the gaps above. Start OnlyBash at the repository
  root instead.
* In the sandbox, **submodules and nested repositories** in the workspace are not
  protected. A command can change the config of a submodule, or make a new
  repository and add it to the index; a plain `git status` of the outer
  repository then runs what that config says.
* In the sandbox, a protected file in a folder where commands write loses its cover for the rest of
  that command when a program outside replaces it meanwhile. The conversation says so. Protect the
  folder where that matters (`protectGit: "all"`, `denyWrite` with a folder).
* In the sandbox, files are readable
  unless listed in `denyRead` or among the [logins hidden by
  default](docs/configuration.md#hidden-logins). Those of npm, the GitHub CLI, git over
  HTTPS, Docker and Kubernetes are not among them. A secret in a file directly in the home
  folder is covered only as the file it was when the command started
  ([close the folder, not the file](docs/configuration.md#hidden-logins)). The daemon, MCP servers, hooks and commands you type
  yourself are not confined ([the whole list](docs/configuration.md#what-is-confined)).
* The check for dangerous removals reads the command's text and can miss one: a
  script file, `find -delete`, another program that deletes, a variable set
  elsewhere. It catches mistakes, not an attacker. In bypass mode it is the only
  question, and `ONLYBASH_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` removes it.
* What counts as a change to your approvals is read from the command's text
  (the names of the files and commands). A script can hide it. The sandbox is the
  limit that holds: commands in it cannot write there.
* `onlybash -p` does not ask whether you trust a repository. It uses a
  `.onlybash/settings.local.json` that git does not track in full. A clone cannot bring such a
  file, an archive with a `.git` folder can.
* An approved hook, MCP server, status line or plugin runs with all your rights,
  outside the sandbox.
* `onlybash mcp serve` asks nobody: what a `deny` or `ask` rule, a hook or the check for
  dangerous removals stops is refused, and whoever can call it can run the rest.
* Without the sandbox a path is checked before a command starts, not while it runs.
  A program that swaps a folder for a link in between can lead a write elsewhere.
* Bearer-token auth is the only built-in authentication. Put OnlyBash behind a real
  identity-aware proxy for multi-tenant deployments.
* Artifacts are references; the server does not provide access control on the
  underlying object store.

# Claude Code settings and environment variables (reference for P23)

Collected 2026-12-11 from Claude Code's documentation:

* https://code.claude.com/docs/en/settings (file locations, precedence)
* https://code.claude.com/docs/en/settings-reference.md (every settings.json key)
* https://code.claude.com/docs/en/env-vars.md (every environment variable)

`settings-keys.txt` and `internal/envvar/claude-code-env-vars.txt` (embedded in the binary for `onlybash config env --all`) are the verbatim names. OnlyBash's
mapping of each one (implemented, renamed, or not applicable and why) is in
`docs/configuration.md` and `onlybash config env`.

[workspace-trust.md](workspace-trust.md) has the question about trusting a folder,
[network.md](network.md) proxies and certificates,
[command-environment.md](command-environment.md) what commands inherit, and what is taken out.

## Files and precedence (highest first)

1. Managed settings (`managed-settings.json`, MDM, server-managed)
2. Command line (`--settings <file-or-json>`, one session)
3. Project local: `.claude/settings.local.json`
4. Shared project: `.claude/settings.json`
5. User: `~/.claude/settings.json`

Array keys such as `permissions.allow` merge across files rather than
override. Environment variables are not a level in the stack; each variable
is decided per key.

## permissions

* `allow`, `ask`, `deny`: arrays of rules: `Bash(npm run *)`,
  `Read(./.env)`, `Edit(src/**)`, `WebFetch(domain:example.com)`,
  `mcp__server__tool`, or a bare tool name.
* `additionalDirectories`: extra working directories.
* `defaultMode`: `default`, `acceptEdits`, `plan`, `auto`, `dontAsk`,
  `bypassPermissions`, `manual` (auto and bypassPermissions only from user
  or managed settings).
* `disableBypassPermissionsMode`: `"disable"`.
* `disableAutoMode`: `"disable"`.
* `blockReadsOutsideWorkingDirectories`, `blockWritesOutsideWorkingDirectories`,
  `denyInsteadOfPrompting`: booleans. The last one (user, managed or
  `--settings`) refuses what would prompt; 20 refusals in a row end the turn.
* Auto mode asks after 3 blocks in a row (two minutes to answer, ↑/↓ to keep
  waiting) or 20 in total; there is no setting for either (read 2026-12-23,
  PRD-076).

"Yes, and don't ask again" ([permissions page](https://code.claude.com/docs/en/permissions.md), read
2026-12-23): a Bash, WebFetch or WebSearch approval is kept for good in `.claude/settings.local.json` at the
root of the git repository (the main checkout for a worktree); an edit approval lasts until the session ends.
A compound command saves one rule for each part that needs approval, at most five; a `cd` inside the working
folder needs none, except with `git`. The dialog writes `Bash(npm test *)`. When the prompt cannot show all
that a lasting answer would allow, it offers only the one-time approval. Compared in
[PRD-074](../../docs/prds/074-keep-an-approval-for-the-project.md#as-built).

Redirections (same page, read 2026-12-23): "for `> file`, `>> file`, or `2> file`, the check covers your `Edit`
allow and deny rules, protected paths, and the working directories. A rule such as `Bash(git commit *)` allows
the command, not the target. A target that starts with `~` or contains a glob character needs your approval."
`/dev/null`, `2>&1` and here-documents are not checked; the files of `tee` are, "including in a pipeline". Protected
paths are listed on the permission modes page; settings rules do not pre-approve them. OnlyBash differs (card
#194): `~/x` is looked up like any path, a rule for exactly the line or a bare `Bash` covers the target, and input
redirections (`< file`) are checked against deny and ask rules only.

`acceptEdits` ([permission modes](https://code.claude.com/docs/en/permission-modes.md), read 2026-12-23): it
"auto-approves common filesystem Bash commands: `mkdir`, `touch`, `rm`, `rmdir`, `mv`, `cp`, and `sed`", with
`LANG=C`, `NO_COLOR=1`, `timeout`, `nice` or `nohup` in front too, except `touch`, "only to paths inside your working
directory or `additionalDirectories`". Still asked: other paths, protected paths, `touch` with an option, a glob or a
prefix, and "all other Bash commands except the built-in read-only set", so `tee` too. A redirection after a
read-only command "adds a check on the target". In auto mode file edits in the working directory are approved,
"except writes to protected paths"; the classifier judges the rest. OnlyBash has no classifier and blocks a write
outside the project or to a protected file (card #232); it reads files outside freely, except the source of `cp` in
`acceptEdits`.

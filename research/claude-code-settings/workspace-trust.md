# Workspace trust in Claude Code

Read on 2026-12-23 from <https://code.claude.com/docs/en/permissions.md> ("Project allow rules and
workspace trust", "When your local settings file needs trust", "What runs before you trust a folder") and
<https://code.claude.com/docs/en/security.md>. Not tried in the program. Used by PRD-070.

- **Where the question comes.** Interactive terminal sessions, in git repositories too. Not `-p` or the SDK,
  which count as accepted. `claude --bg` asks first in a terminal; where no dialog can appear it exits with
  `Workspace not trusted`.
- **What the answer is kept under.** In a repository its root, or the main checkout's root for a worktree;
  repositories nested in it, such as submodules, are separate. Outside a repository the start folder, with
  its subfolders apart from git repositories in them. In the home folder it holds for that session and is
  not written to disk.
- **git** runs only after trust, or in `-p`/SDK.
- **Committed settings.** `permissions.allow` and `additionalDirectories` apply after trust; `deny` and
  `ask` always.
- **`settings.local.json`.** Untracked, it needs no trust of its own once git may be asked. Tracked, or in a
  symlinked `.claude`, it counts as the repository's and waits for trust.
- **A trusted parent only.** Hooks, `env` and helper commands run; allow rules, `additionalDirectories` and
  `headersHelper` wait for the dialog, which appears again; `.mcp.json` servers ask.
- **`-p` in a folder never trusted.** Hooks, `env`, helper commands and `.mcp.json` servers run without a
  question; allow rules, `additionalDirectories` and `headersHelper` do not, with a warning.

# Configuration, providers, sign-in and the daemon

OnlyBash keeps everything that belongs to a user in **`~/.onlybash`**
(`$ONLYBASH_HOME` overrides it):

| Path | What |
| --- | --- |
| `settings.json` | User settings (`onlybash config init` writes a starter one; `onlybash config set` edits it). |
| `auth.json` | Stored credentials: API keys, the ChatGPT session and your [OnlyBash account](account.md) (mode 0600). |
| `daemon.lock` | The running per-user daemon: pid, version, URL, start time, who started it. |
| `daemon/control.key` | Bearer token for the daemon (0600). |
| `daemon/running` | Empty. The running daemon holds a lock on it, so that there is only one. |
| `daemon.log` | The daemon's log (`onlybash logs`). From 10 MB on, its older part is in `daemon.log.1`; see [what limits the rest](OPERATIONS.md#what-is-on-the-disk-and-what-limits-it). |
| `crashes/` | A log for each failure of OnlyBash itself: time, version, reason and stack, without the text of a panic (it could be private). The newest 20 are kept. |
| `daemon/last-ending.json` | When and how the last daemon ended unexpectedly; `onlybash doctor` shows it. |
| `daemon/stderr` | What Go prints as a daemon dies. The next start moves the safe part into `crashes/` and empties it. |
| `sessions/` | Session workspaces (the default `dataDir`). |
| `own-commands/` | Your `!` commands while they run: the line, its output so far, and who has it, the terminal or the daemon. A folder goes when its command has ended. Sandboxed commands do not see it. |
| `telemetry-id` | A random id for [monitoring.md](monitoring.md), made only when you turn the export on. |
| `snapshots/` | File snapshots, one private git repository per project (mode 0700); see [File snapshots](#file-snapshots). |

The design follows Claude Code's `~/.claude` (settings hierarchy, `env`,
`apiKeyHelper`, `permissions`, managed settings, a lock-file-discovered
background daemon). **The file format is Claude Code's `settings.json`**: a
file written for Claude Code loads in OnlyBash unchanged (see
[Claude Code parity](#claude-code-parity)), and Claude Code's environment
variables work too ([env-vars.md](env-vars.md)).

**Start here:**

```sh
onlybash config init        # writes ~/.onlybash/settings.json, only if there is none
onlybash config providers   # which providers are ready, and what the rest need
```

`config init` never touches an existing file (`config init --print` shows
the template instead). The file it writes has good defaults (auto
permission mode with `.env` and `secrets/` reads denied, a prompt before
`git push`, prompt caching and auto-compaction on) and three commented,
disabled example providers to copy: an OpenAI-compatible gateway, a local
model server, and an Anthropic-compatible gateway, each with
`"discoverModels": true`. See [Add a provider](#add-a-provider).

## Settings files

Settings are layered like Claude Code's. From **highest** precedence to lowest:

1. **Environment variables** (`ONLYBASH_*`, see below).
2. **Managed settings**, set by an administrator:
   `/etc/onlybash/managed-settings.json` (Linux),
   `/Library/Application Support/OnlyBash/managed-settings.json` (macOS),
   `C:\ProgramData\OnlyBash\managed-settings.json` (Windows);
   `ONLYBASH_MANAGED_SETTINGS` overrides the path.
3. `--settings FILE|JSON`: [settings for one conversation](#settings-for-one-conversation).
4. `./.onlybash/settings.local.json`: personal project settings (do not commit;
   when git tracks this file it counts as a committed one, and OnlyBash
   [asks](#trusting-a-folder) whether you trust the folder first).
5. `./.onlybash/settings.json`: shared project settings (commit it).
   A committed project file only narrows: see [What a committed file may set](#what-a-committed-file-may-set).
   `--setting-sources user,project,local` picks which files apply, and whose skills,
   commands, agents and workflows.
6. `~/.onlybash/settings.json`: user settings.
7. **Built-in provider definitions**:
   [`internal/config/defaults/providers.json`](../internal/config/defaults/providers.json),
   embedded in the binary.

Scalars in a higher layer replace lower ones; maps (`env`, `providers`,
`headers`, `modelPricing`) merge key by key, and lists (`permissions.allow`
… , `availableModels`) are combined, so a project file can override one
provider field without restating the rest. Claude Code keys that OnlyBash
has no use for are accepted and listed by `onlybash config`. Any other
unknown key is reported with the file's name and, for a typo, the likely right
one: in your own or the managed file as an error when a command starts, in a
[committed file](#what-a-committed-file-may-set) as a warning, since that file
may be meant for a newer OnlyBash. A settings file or `.mcp.json` is a regular file of at
most 4 MiB, or a link to one: anything else, such as a pipe, is reported and not read.
`"$comment"` (a string or a list of strings) may appear at the top level, in
a provider and in `permissions`: it is ignored.

### Settings for one conversation

`onlybash --settings FILE` (or the JSON text itself) means the same as a settings
file, for this conversation: in the terminal interface, with `-p` and `--bg`, and
in its subagents and the sessions it starts. It counts over your own and the
project's files and under the managed settings. Rules and other lists are
combined with theirs. `--bare` and `--setting-sources` do not leave it out; other
flags (`--model`, `--permission-mode`) go before it. Give it again with
`--continue` or `--resume`: it is not saved with the conversation.

```sh
onlybash -p "tidy the docs" --settings '{"permissions":{"ask":["Bash(git push *)"]},"sandbox":{"mode":"workspace-write"}}'
```

* The daemon serves all your conversations, so a key that belongs to it cannot
  differ in one of them: `providers`, `modelPricing`, `apiKeyHelper`, `customHeadersHelper`, `gcpAuthRefresh`, `awsAuthRefresh`, `awsCredentialExport`, `budgetExceededCommand`, `disableWebUI`, `webUINewConversations`,
  `enableHooks`, `allowManagedHooksOnly`, `allowedHttpHookUrls`, `httpHookAllowedEnvVars`, `enabledPlugins`, `pluginConfigs`,
  `extraKnownMarketplaces`, `goalFlow`, `remoteHosts`, `fabric`, `acceptRemoteSpawn`,
  `executor`, `sandboxImage`, and where the daemon runs, stores and logs. Such a
  key ends the start with a message that names it, unless your settings files say
  the same, so a copy of your settings file works.
* `env` reaches the commands, hooks and MCP servers of this conversation and its
  subagents, and the `!` commands you type, over the same names in your environment. As in
  Claude Code that includes `PATH` and `LD_PRELOAD`. What looks like a key reaches them too: you
  named it. A variable that OnlyBash reads itself ([the list](env-vars.md)), `HOME`, and every
  `ONLYBASH_*` and `CLAUDE_CODE_*` name end the start with a message that names them.
  With the Docker executor the values are on the command line of `docker run`, where other users
  of this machine can read them in the process list.
* `hooks` run besides those of the files, without an approval: you wrote them on the
  command line. `/hooks` shows them. `disableAllHooks` and
  `allowManagedHooksOnly` in the managed settings switch them off, and so does
  `disableAllHooks` in your own file unless `--settings` has it as `false`. None run with `--bare`.
* **`env` and `hooks` are taken from you only.** A command, hook or MCP server that OnlyBash runs
  cannot start a conversation with them: `onlybash -p --settings …` ends there with a message.
  On Linux and Windows the daemon checks which process is connected; on macOS the
  program looks at `ONLYBASH_IN_COMMAND` in its environment. A schedule, a tool of the agent and
  another computer cannot send settings at all.
* `sandbox` can turn the [command sandbox](#command-sandbox) on or make it stricter,
  not loosen yours; `sandboxNetwork` can be turned off.
* `defaultSessionBudgetUsd` counts for this conversation in place of yours and the
  project's; one in the managed settings goes before it.
* `disableAllHooks` switches your hooks and the project's off, not the managed ones.
* A Claude Code key that OnlyBash has no use for is named in a warning.
* A server that others share takes only `permissions` from a conversation; any other
  key fails the task with a message.

### A settings file that cannot be read

A file with a syntax error, a value of the wrong type, no read permission, or a
link that leads nowhere may hold `deny` rules nobody can see. So **no turn
starts** while one of the files that apply to it is in that state,
in any permission mode, bypass included, and nobody is asked. The error names
the file and the reason. Correct the file, then send the message again:

```sh
onlybash config check     # in the project's folder: every file, and what is wrong with it
```

* `onlybash config` and `config check` work with a broken file, and a TUI that is
  open stays open. A new `onlybash` or `onlybash -p` stops with the same reason.
* A turn that is running keeps the rules it started with. If the agent breaks a
  file, the result of that tool call says so (`settings_notice`), so that it can
  correct it. Subagents do not start meanwhile.
* A schedule's run is recorded as failed with the reason. A goal-max run pauses
  (`settings_unreadable`) and can be resumed.
* An unknown key does not stop a turn: the rest of the file applies, its `deny`
  rules included. `config check`, the warning when a command starts and
  `/permissions list` name the key. A misspelled `"dney"` is such a key, so its
  rules do not apply; look at the warning. Only an unknown key inside `sandbox`
  stops turns, since it may have been a restriction.
* A permission rule that is neither `Tool` nor `Tool(content)`, such as `Bash(rm *) now`, is
  about no call. `config check` names it; look there when a `deny` rule does nothing.
* A missing file is fine. So is one that is just being saved: OnlyBash looks
  again for a quarter of a second first.
* **Managed settings always apply**: their permission rules, sandbox and
  switches hold with `--bare`, with any `--setting-sources`, and in subagents
  and schedules. `--bare` reads permission rules from no other file, and
  `--setting-sources` leaves out the files it does not name.
* **No hooks run with `--bare`, managed ones included.** What must hold in every
  run belongs in the managed `deny` rules, not in a hook. `--require-hooks` with
  `--bare` stops the run.
* A file that is left out does not stop a turn (unless it may ask for the
  [command sandbox](#command-sandbox)), but the user's own may have turned a
  switch off. So while a file they are read from is broken, `webTools`,
  `spawnSessions`, `acceptRemoteSpawn` and `subagentWorktrees` count as off, no
  command in a skill runs, and the session says so once. When it cannot be told whether `projectWorkspace` is
  off, a run for a project stops and names the file, since it might otherwise
  work in a folder you do not expect.

[SECURITY.md](../SECURITY.md#settings-that-cannot-be-read) lists what every
other setting does then.

### Managed values that cannot be read

In the managed settings a value that OnlyBash cannot read, `"yes"` where `true` belongs for example,
does not leave a restriction out. It counts as below until the administrator corrects it, as in
Claude Code ([its page](https://code.claude.com/docs/en/managed-settings#keys-that-fail-closed)). The start,
`onlybash config check` and `onlybash doctor` name the key. `null` takes a key away.

| Key | An unreadable value counts as |
| --- | --- |
| `disableAutoMode`, `permissions.disableAutoMode`, `permissions.disableBypassPermissionsMode` | `"disable"` |
| `permissions.defaultMode` | `default`, which is manual |
| `allowManagedHooksOnly`, `allowManagedMcpServersOnly`, `allowManagedPermissionRulesOnly`, `disableBundledSkills`, `disableSkillShellExecution`, `disableWebUI`, `disableWorkflows`, `permissions.blockReadsOutsideWorkingDirectories`, `permissions.blockWritesOutsideWorkingDirectories`, `permissions.denyInsteadOfPrompting`, `autoMode.classifyAllShell` | `true`; `"true"` and `"false"` in quotes count without them |
| `strictPluginOnlyCustomization` | `true`, which locks all four; a name in the list that is unknown locks nothing |
| `allowedMcpServers`, `allowedChannelPlugins`, `strictKnownMarketplaces`, `allowedHttpHookUrls`, `httpHookAllowedEnvVars` | an empty list, which allows nothing; of a list, the entries that can be read |
| `disableAllHooks` | not there: `true` would turn the managed hooks off too |
| `requiredMinimumVersion` with a text that is no version | not there |

Any other value of the wrong type stops every turn, as in your own files: `permissions.deny` and
`permissions.ask` too, where Claude Code goes on without the list. So does a `maxEffortLevel` that is no level.

### What a committed file may set

Anyone who can push to a repository can write its `.onlybash/settings.json`,
so OnlyBash takes only these keys from it. The rest are dropped with a warning
that names them, and the run goes on. Put them in `settings.local.json` or
your user settings instead.

| Key | From a committed file |
| --- | --- |
| `provider`, `model`, `goalFlow` | Applies. The provider must be built in or defined in your own settings; otherwise yours stays, with your model. |
| `providers.NAME` | Only `model`, `models`, `discoverModels`, `hidden` and `disabled`, for a provider you have. Never `baseUrl`, `headers`, or anything about keys. |
| `permissions` | `ask` and `deny` rules, and `"disable"` for the two `disable…Mode` keys. |
| `env` | `CI`, `TZ`, `LANG`, `LC_*`, `NO_COLOR`, `FORCE_COLOR`, `NODE_ENV`, `RAILS_ENV`, `PYTHONUNBUFFERED`, `RUST_LOG` and others like them ([the list](../internal/config/committed.go)), and names starting with `APP_`, `PROJECT_`, `VITE_`, `NEXT_PUBLIC_` or `REACT_APP_`. |
| `webTools`, `spawnSessions`, `acceptRemoteSpawn`, `projectWorkspace`, `sandboxNetwork`, `autoMemoryEnabled`, `localModelDetection`, `promptSuggestionEnabled`, `awaySummaryEnabled`, `autoContinueAtUsageLimit`, `useAutoModeDuringPlan`, `bashEditDiffEnabled` | Only `false`. The first four, and `subagentWorktrees`, then hold for the runs in this project; `settings.local.json` cannot turn one on either when your user or the managed settings turn it off. |
| `disableSkillShellExecution`, `disableWorkflows` | Only `true`. |
| `ultracode`, `workflowKeywordTriggerEnabled`, `enableWorkflows`, `alwaysThinkingEnabled` | Only `false`. |
| `mode`, `availableModels`, `skillOverrides` | Only what is narrower than your own setting. |
| `agent`, `outputStyle`, `language`, `attribution`, `includeCoAuthoredBy` | Only in a repository you trust. |
| `mcpServers`, `hooks` | Wait for your approval. |
| `theme`, `spinnerVerbs`, `spinnerTipsEnabled`, `showTurnDuration`, `timeFormat`, `timeZone`, `terminalProgressBarEnabled`, `terminalTitleFromRename`, `emojiCompletionEnabled`, `showClearContextOnPlanAccept`, `viewMode`, `verbose`, `autoScrollEnabled`, `wheelScrollAccelerationEnabled`, `maxProseWidth`, `syntaxHighlightingDisabled`, `respondToBashCommands` and `idleCompaction` (only `false`), `spinnerTipsOverride` (only plain texts in `tips`), `askUserQuestionTimeout`, `logLevel`, `logFormat`, `fileSnapshots`, `subagentWorktrees`, `worktree` (its `symlinkDirectories`, `sparsePaths` and `bgIsolation` only in a repository you trust), `autoCompact`, `autoCompactTokens`, `instructionIndex`, `maxOutputTokens`, `promptCaching`, `promptCacheTTL`, `repeatCallNotice`, `effortLevel`, `modelSettings`, `disabledMcpjsonServers`, `disabledMcpServers`, `respectGitignore`, `copyFullResponse`, `copyOnSelect`, `bashOutputMaxChars`, `showThinkingSummaries` | Applies. |

`settings.local.json` is yours, and applies in full, in a git checkout that
lists the file as untracked. When git tracks it, is missing or fails, or the
folder is under another version control system, the file is treated as
committed. `git rm --cached .onlybash/settings.local.json` makes a tracked one
yours.

### Trusting a folder

OnlyBash asks `Do you trust this folder?` before it works in one, as Claude Code
does. The question has a screen of its own, with the folder, the settings files that
count after a yes, a `⚠` at those that can run commands with the names of these
settings, and what the local ones set (`PgUp` and `PgDn` move through a long list).

* It starts on the no: Enter says no, `↓` and Enter say yes, Esc leaves it open and
  you are asked next time. Ctrl+C ends OnlyBash.
* Nothing else answers. Text that you typed before the question came up, or type or
  paste into it, is dropped, and so is the Enter behind it.
* In a window that is too small to show the question, only no is possible.
* In screen reader mode (`axScreenReader` in your own settings, or the variable) and with `TERM=dumb`
  it is a line in the shell instead: `y` or `n`, then Enter. Any other word asks again; an
  empty line leaves it open. Here too, and at every other question that OnlyBash asks on a line
  (`onlybash purge`, `hooks approve`, `plugin install`, …), only what you type after the
  question answers it. What you typed before is dropped; on Linux and macOS a line says so. Answers that a
  script sends through a pipe count as before.

**In a git checkout** the question comes once per repository, before the terminal
client opens or `--bg` starts a session, and before git runs there: the
repository's own git configuration can start programs.

* Yes covers the whole repository and its worktrees, and is not asked again when
  settings change. A repository nested in it, or a submodule, is asked about on
  its own.
* No starts nothing, and you are asked next time.
* `--bg` with no terminal to ask on, as in a script, does not start and names the
  command to run. So does the client when its input is a pipe.
* `-p` never asks: it uses your untracked `settings.local.json`, so look at a
  repository you did not write before you run it there.
* Trust does not widen what a [committed file](#what-a-committed-file-may-set)
  may set. Hooks, plugins and a repository's MCP servers keep their own approval.

**Outside git** nothing says who wrote a folder's `.onlybash/settings.local.json`:
it may have come out of an archive. So the question is about that file, once per
folder, and only when it sets something risky. The same goes for a folder inside a
home folder kept in git.

* Yes uses the file in full. No ignores what a committed file could not set
  either, and also its `mcpServers`. Esc decides nothing: they are ignored for now, and you are asked
  next time.
* **With nobody to ask** (`-p`, the daemon, scripts) those keys are ignored, the
  rest applies, and a warning names them and the command to run. `--bg` does not
  start until you have answered.

**In your home folder** itself a yes holds for that session only.

```sh
onlybash trust                      # this folder or its repository: shows the settings, then asks
onlybash trust ~/work/app           # another folder
onlybash trust --hash sha256:…      # scripts: only if the settings still have this hash
onlybash trust --revoke             # forget the answer
```

* The answer is kept in `~/.onlybash/folder-trust.json`: for a repository by its
  path, outside git for exactly these settings in this folder, so that changing one
  of them by hand asks again. Moving or copying the folder asks again too.
* The same file keeps your answer about
  [imports from outside the folder](#importing-files).
* What OnlyBash writes for you (a saved permission rule, `config set --local`,
  `mcp add`) needs no question, unless the file already has settings you have
  not trusted: then nothing is written and you are told what to run.
* Outside git a file with nothing risky in it is never asked about. Hooks and plugins keep
  their own approval.
* A running daemon takes environment variables over with `onlybash restart`.
* The answer covers the settings, not the scripts they name.
* **An archive can contain a `.git` folder.** It then looks like a checkout of
  yours, and OnlyBash does not ask. Look at `.onlybash` in such a folder first.

```jsonc
{
  "provider": "anthropic",            // the active provider (a key of "providers" or an alias)
  "model": "",                        // default model for new agents; empty = the provider's
                                      // first model from <baseUrl>/models (nothing is built in)
  "availableModels": [],              // limit /model to these ids ("prefix*" allowed)
  "fallbackModel": [],                // models to go on with when the model is not available (see below)
  "modelPricing": {},                 // USD per million tokens, by model id (see below)
  "repeatCallNotice": [],             // e.g. [3, 5, 8]: say so in the result of the Nth identical tool call in a row
  "apiKeyHelper": "",                 // command printing the active provider's key
  "customHeadersHelper": "",          // command printing headers for its requests as JSON (see below)
  "awsAuthRefresh": "",               // command that signs in to AWS again (config-guide.md, "Amazon Bedrock")
  "awsCredentialExport": "",          // command printing AWS credentials as JSON
  "gcpAuthRefresh": "",               // command that signs in to Google Cloud again
  "permissions": {                    // Claude Code's block (see "Permissions")
    "defaultMode": "auto",
    "allow": [], "ask": [], "deny": ["Read(./.env)"],
    "additionalDirectories": []
  },
  "mode": "autonomous",               // TUI start mode: guided | adaptive | autonomous
  "env": {                            // exported to OnlyBash and every command its agents run
    "HTTPS_PROXY": "http://proxy:3128" // proxies and certificates: network.md
  },
  "providers": { /* see below */ },
  "server": "",                       // use this API instead of the per-user daemon
  "apiToken": "",                     // bearer token for "server"
  "daemonIdleMinutes": 60,            // daemon exits after this long unused (-1 = never)
  "daemonAutoUpgrade": "idle",        // a client with another build: idle (replace the daemon), prompt (say so) or off
  "goalFlow": {                       // goal-max (PRD-026); `onlybash config check` reports bad values
    "models": {"implement_goal": "big-model", "verify_goal": "small-model"}, // a model per phase (clarify, decide_goals, implement_goal, verify_goal, summarize); must be in availableModels when that is set
    "maxPhaseAttempts": 5,            // idle turns a phase may take before it gives up (at most 20; turns that worked get three times this)
    "skipClarify": false,             // start every run at decide_goals
    "limits": {"maxGoals": 1000, "maxGoalTextChars": 4096, "maxReasonChars": 2048, "maxReceipts": 128} // ceilings 10000, 65536, 16384, 1024
  },
  "agentRetentionDays": 7,           // delete unreferenced auto-created agents after this many days (-1 = never, 0 = as soon as unreferenced)
  "cleanupPeriodDays": 30,            // delete conversations not used for this many days; without it nothing is ever deleted (see Deleting old conversations)
  "maxOutputTokens": 128000,          // cap on each model reply
  "promptCaching": true,              // send prompt-caching hints to providers
  "promptCacheTTL": "5m",             // 5m | 1h, where the provider lets the caller choose
  "autoCompact": true,                // summarise the conversation when it gets large
  "autoCompactTokens": 400000,        // the window for it: starts 33,000 tokens earlier
  "compactMethod": "text",            // text | warm: warm reuses the provider's prompt cache (see Compaction)
  "compactKeepTokens": 0,             // keep about this many tokens of the newest messages word for word
  "effortLevel": "medium",            // reasoning effort: low | medium | high | xhigh | a word of your provider's (see Reasoning effort)
  "modelSettings": {"gpt-6-luna": {"effortLevel": "high"}}, // the effort of one model; /effort writes it
  "alwaysThinkingEnabled": true,      // false: answers without thinking, where the model can (see Without thinking)
  "showThinkingSummaries": false,     // true: Ctrl+O shows a summary of what Claude thought (see What Claude thinks)
  "statusLine": {"type": "command", "command": "~/bin/status.sh"}, // its output under the footer (tui.md#status-line)
  "axScreenReader": false,             // true: the TUI as plain lines for a screen reader; user settings only (docs/tui.md, Accessibility)
  "prefersReducedMotion": false,       // true: nothing in the TUI moves; unset: as the system asks (GNOME, macOS)
  "editorMode": "normal",              // keys in the TUI's prompt: normal or vim (/config; docs/tui.md, Vim keys)
  "vimInsertModeRemaps": {"jj": "<Esc>"}, // two keys that leave vim's INSERT mode; user settings only
  "agent": "reviewer",                // new conversations run as this agent file (docs/agents.md); --agent wins
  "outputStyle": "default",           // how the model answers: default, Proactive, Concise, Explanatory, Learning or your own (docs/output-styles.md)
  "language": "Japanese",             // the language of the answers, by any name
  "interfaceLanguage": "en",          // the language of the TUI itself: en, de or auto (as the locale says); user settings only (docs/i18n.md)
  "attribution": {"commit": "Made-With: tools", "pr": ""}, // the last lines of commits and pull requests; "" or false: none
  "claudeMdExcludes": ["**/vendor/**/CLAUDE.md"], // instruction files to leave out (see Project memory)
  "companyAnnouncements": ["Read docs.example.com first"], // one of them shows when the TUI starts
  "copyFullResponse": false,          // true: /copy takes the whole answer without a list
  "copyOnSelect": true,               // false: what you mark with the mouse is copied by Ctrl+C only
  "respectGitignore": true,            // false: the files after @ include those that .gitignore names
  "fileSuggestion": {"type": "command", "command": "~/bin/files.sh"}, // lists the files after @ (docs/tui.md)
  "spellcheck": {"enabled": false},    // underline words that aspell, hunspell or ispell do not know (tui.md#spelling)
  "bashEditDiffEnabled": true,         // show which files a command changed in every permission mode (tui.md#what-a-command-changed)
  "bashOutputMaxChars": 30000,         // characters of a command's output that the model reads, 4000 to 128000
  "theme": "dark",                     // TUI colours: dark, light, dark-daltonized, light-daltonized, dark-contrast, light-contrast, dark-ansi, light-ansi, auto or custom:NAME (tui.md#themes)
  "spinnerVerbs": {"mode": "append", "verbs": ["Pondering"]}, // this and those down to maxProseWidth: tui.md#screen-settings
  "spinnerTipsEnabled": true,
  "spinnerTipsOverride": {"label": "Acme tip", "tips": ["Run make check first"]}, // tips of your own (tui.md#tips-of-your-own)
  "footerLinksRegexes": [{"type": "regex", "pattern": "(?<key>PROJ-\\d+)", "url": "https://issues.example.com/browse/{key}"}], // tui.md#links-in-the-footer; user settings only
  "externalEditorContext": false,      // true: ctrl+g shows the last answer above the prompt; user settings only
  "idleCompaction": true,              // false: no compaction while you are away (tui.md#compaction-while-you-are-away)
  "showTurnDuration": true,
  "timeFormat": "24-hour",
  "timeZone": "Europe/Dublin",
  "showNotificationPreviews": true,   // false: a notification names the folder, nothing of the conversation
  "terminalProgressBarEnabled": true,
  "terminalTitleFromRename": true,
  "emojiCompletionEnabled": true,
  "syntaxHighlightingDisabled": false,
  "useAutoModeDuringPlan": true,       // false: in plan mode you are asked, not auto mode's judge (#plan-mode)
  "respondToBashCommands": true,       // false: a "!" command starts no answer (tui.md#screen-settings)
  "defaultShell": "bash",              // or powershell: what runs "!" commands; unset it is $SHELL (tui.md#screen-settings)
  "showClearContextOnPlanAccept": false, // true: a plan can start a new conversation (tui.md#screen-settings)
  "viewMode": "default",               // or verbose, focus: the view a conversation starts in (tui.md#the-focus-view)
  "verbose": false,
  "autoScrollEnabled": true,           // false: the view stays while output arrives
  "wheelScrollAccelerationEnabled": true, // false: each notch of the wheel moves as far (tui.md#scroll-speed)
  "maxProseWidth": 100,                // text of answers wraps there, from 40; not set: the window's width
  "promptSuggestionEnabled": false,    // true: a suggested next prompt after an answer, one more request each (tui.md#suggested-next-prompt)
  "awaySummaryEnabled": true,          // a recap when you come back (tui.md#recap)
  "autoContinueAtUsageLimit": true,    // go on when a rate limit ends (tui.md#when-a-rate-limit-stops-the-turn)
  "askUserQuestionTimeout": "never",   // or 60s, 5m, 10m (tui.md#questions-that-nobody-answers)
  "preferredNotifChannel": "auto",    // how the terminal tells you that OnlyBash finished or asks (docs/tui.md, Notifications)
  "skillOverrides": { "pdf": "off" }, // name-only | user-invocable-only | off (see /skills)
  "ultracode": false, // true: the model plans workflows without being asked (docs/workflows.md)
  "workflowKeywordTriggerEnabled": true, // false: the word ultracode in a prompt is only a word
  "workflowSizeGuideline": "small", // aim for fewer than 5 agents a workflow; medium: 10, large: 50, unrestricted
  "enableWorkflows": true, // false: no workflow scripts for you (Dynamic workflows in /config); a project may only set false
  "disableWorkflows": false, // true: no workflow scripts (docs/workflows.md); a project may only set true
  "disableWebUI": false, // true: no browser UI, onlybash web (docs/web.md); user and managed settings only
  "webUINewConversations": false, // true: a browser may begin conversations in folders that you know and trust (docs/web.md); user and managed settings only
  "disableSkillShellExecution": false, // true: no command in a skill runs (docs/skills-and-mcp.md); a project may only set true
  "enabledPlugins": { "fmt@team": true }, // installed plugins, on or off; a project's true only suggests (docs/plugins.md)
  "pluginConfigs": { "fmt@team": { "options": { "width": 100 } } }, // values plugins ask for; yours and the managed ones only (docs/plugins.md)
  "extraKnownMarketplaces": {},       // marketplaces a project suggests (docs/plugins.md)
  "instructionIndex": true,           // name nested AGENTS.md files and rules with paths in the prompt (see Project memory)
  "localModelDetection": true,        // look for Ollama, LM Studio … on this computer when /model opens (see Local models)
  "webTools": true,                   // web_fetch and web_search (see docs/web-tools.md)
  "webSearch": "provider",            // web_search asks the model provider's API (Anthropic's); left out or "default": the search pages, or Brave with BRAVE_API_KEY
  "projectWorkspace": true,           // agents work in the folder you started from
  "fileSnapshots": true,              // snapshot the project's files around each turn, for /rewind n files|both
  "agentDefinitions": true,           // offer agents described in files; user and managed settings only (see docs/agents.md)
  "agentModels": {"haiku": "openrouter/some-small-model"}, // model names in agent files; user and managed settings only
  "subagentWorktrees": true,          // each subagent gets its own git worktree
  "worktree": {                       // new worktrees (docs/reference.md, Worktrees)
    "baseRef": "fresh",               // fresh | head: where they start
    "symlinkDirectories": ["node_modules"], // ignored folders they get as links
    "sparsePaths": ["packages/api"],  // the only folders they have
    "bgIsolation": "worktree"         // worktree | none: whether a /fork copy makes its own before it changes files
  },
  "spawnSessions": true,              // spawn_session / session_status: agents start other sessions (daemon only)
  "backgroundWake": true,             // the daemon starts a turn when an idle session's background work ends; a project may only turn it off
  "backgroundWakeLimit": 10,          // how many such turns in a row without a prompt from you; a project may only lower it
  "defaultSessionBudgetUsd": 5,       // what a conversation may cost; 0 or left out: no limit. A project may only lower it (see Budgets)
  "budgetExceededCommand": "~/bin/over-budget.sh", // run when a budget ends a turn; user and managed settings only
  "notifySpawner": "wake",            // wake | queue | turn: how a spawned session's finished turn reaches its idle spawner
  "acceptRemoteSpawn": true,          // this server accepts sessions other daemons start here (POST /v1/remote/spawn)
  "fabric": {"acceptSpawn": false},   // user/managed settings only: other machines of the cluster may start sessions here (PRD-014)
  "remoteHosts": {                    // user/managed settings only: other OnlyBash servers runs may use
    "box": {"url": "https://box:8443", "tokenEnv": "BOX_TOKEN", "allowSpawn": true, "maxSessions": 3}
  },
  "mcpServers": {                     // MCP servers (see docs/skills-and-mcp.md)
    "files": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
               "toolLoading": "on-demand" }   // eager | on-demand: send only tool names until one is used (default) (skills-and-mcp.md#on-demand-tools)
  },
  "enabledMcpjsonServers": ["db"],    // approve project (.mcp.json) servers, as they are when first seen
  "enableAllProjectMcpServers": false,
  "dataDir": "~/.onlybash",
  "executor": "local",                // local | docker | none
  "sandboxImage": "python:3.12-slim",
  "sandboxNetwork": false,            // network for Docker and sandboxed commands
  "sandbox": {"mode": "off"},         // user/managed settings only: off | read-only | workspace-write (see "Command sandbox")
  "transport": "memory",              // memory | nats
  "natsUrl": "nats://127.0.0.1:4222",
  "dbUrl": "",                        // PostgreSQL DSN; empty = in memory
  "apiAddr": ":8080",                 // for `onlybash server`
  "logLevel": "info",
  "logFormat": "json"
}
```

<a id="env-and-the-shell"></a>
**`env` and the shell.** As in Claude Code, a value in `env` takes the place of the one
your shell has. The managed file comes last, so what an administrator sets there holds;
before it your `settings.local.json`, then your own file.

* For one start with another value, such as `ANTHROPIC_MODEL=x onlybash`, take the
  variable out of `env`, or use a flag (`--model x`). `onlybash config check` names each
  variable that your shell and the settings give different values, without the values.
* A [committed file](#what-a-committed-file-may-set) replaces nothing: its harmless
  variables count only where neither your shell nor your own files have one.
* `""` cancels a variable of the shell for OnlyBash; what it starts gets the empty value.
* These stay the shell's, whatever `env` says: `HOME`, `USERPROFILE`, `ONLYBASH_HOME`,
  `ONLYBASH_CONFIG_DIR`, `ONLYBASH_MANAGED_SETTINGS`, `ONLYBASH_RESUME_HINT_COMMAND` and
  the [two that turn questions off](#dangerous-removals).
* `/cd` gives every variable back its value of the shell, then applies the new folder's `env`.
* The daemon serves all your projects with one environment, that of its start. `env` of the
  project it was started in is part of it: see [the daemon](#the-per-user-daemon).

### Editing from the command line

Recipes for the common setups (a gateway on `localhost:4000`, ChatGPT,
several providers, per-project settings) are in
[config-guide.md](config-guide.md).

```sh
onlybash config                      # effective configuration, its sources, ignored Claude Code keys
onlybash config init                 # annotated starter settings.json; when one exists,
                                     # writes ~/.onlybash/settings.example.json instead
onlybash config providers            # every provider, its API, and what it still needs
onlybash config add-provider gw --api anthropic --base-url http://localhost:4000 --auth none --use
                                     # define a provider in one step and list its models
onlybash config env                  # environment variables OnlyBash reads, and which are set
onlybash config env --all            # every Claude Code variable and its OnlyBash counterpart
onlybash config get model            # the value in effect, its file, and what it overrides; keys and tokens as ***
onlybash config set model MODEL-ID   # an id /model lists
onlybash config set --project model MODEL-ID   # .onlybash/settings.json
onlybash config set --local permissions.defaultMode acceptEdits   # .onlybash/settings.local.json
onlybash config set env.HTTPS_PROXY http://proxy:3128
onlybash config set providers.openai.discoverModels false
onlybash config unset model
onlybash config check                # validate every settings file and the provider
onlybash config path
```

`config set` writes the user file (or, with `--project`/`--local`, the
project's) with mode 0600. A value that parses as a JSON literal (`true`,
`5`, `["a","b"]`, `{...}`) is stored as JSON; anything else is stored as a
string. A value OnlyBash knows to be invalid (an unknown `api`, `auth`,
`mode`, `permissions.defaultMode`, `executor`, `logLevel`,
`promptCacheTTL`, a `baseUrl` without `http://`/`https://`) is refused and
nothing is written. A running daemon uses the change from the next turn on. For a
setting that it reads only when it starts, `set` and `unset` say so: `onlybash
restart` ([which](#the-per-user-daemon)).

`config add-provider NAME` flags: `--api openai|responses|anthropic|codex`,
`--base-url URL`, `--auth apiKey|optional|none`, `--key-env VAR`,
`--key-helper CMD`, `--model ID`, `--local`, `--use` (make it the active
provider), `--scope user|project|local`. It writes `providers.NAME` with
`discoverModels`, then asks `<baseUrl>/models` and prints what it lists, or
why it could not.

## Providers are settings

Every provider, built-in or yours, is an entry under `"providers"`. The
built-ins are ordinary entries in the embedded defaults file
([`providers.json`](../internal/config/defaults/providers.json)), so you
override or extend them the same way you define a new one.

**OnlyBash builds in no model names, context sizes or prices.** Each
provider's models come from the provider itself: with
`"discoverModels": true` OnlyBash asks `<baseUrl>/models` and `/model`
lists the answer. With no `"model"` set, an agent uses the first model the
provider lists. Every built-in provider discovers its models; Azure
[only after `az login`](config-guide.md#azure).

**Google Gemini** is asked at its own endpoint for Chat Completions with
`GEMINI_API_KEY` or `GOOGLE_API_KEY`. The signatures of its thoughts are kept with the
tool calls and go back to Google only, as Gemini 3 and later require. It was written from
Google's documentation and never tried with a real key.

### Add a provider

1. **Write the entry** in `~/.onlybash/settings.json` (or the project's
   `.onlybash/settings.local.json`; not the committed file). `onlybash config init` gives you three to
   copy. For an OpenAI-compatible API (any `/v1/chat/completions` server:
   LiteLLM, Portkey, vLLM, a company gateway):

   ```jsonc
   {
     "providers": {
       "gw": {
         "title": "Team gateway",
         "api": "openai",                        // openai | anthropic | codex
         "baseUrl": "https://llm.example.com/v1",// /models is read from here: …/v1/models
         "apiKeyEnv": ["GATEWAY_KEY"],           // or apiKeyHelper, or `onlybash auth login gw`
         "discoverModels": true                  // /model lists <baseUrl>/models
       }
     }
   }
   ```

   The same with the CLI:

   ```sh
   onlybash config set providers.gw.api openai
   onlybash config set providers.gw.baseUrl https://llm.example.com/v1
   onlybash config set providers.gw.apiKeyEnv '["GATEWAY_KEY"]'
   onlybash config set providers.gw.discoverModels true
   ```

2. **Check it**: `onlybash config providers` shows `gw`, `READY yes` once
   the key is found, and `first of /models` as its default model.

3. **Use it**: `onlybash config set provider gw`, or pick a model under
   *Team gateway* in `/model` in the TUI. `/model` shows exactly what the
   provider's `/models` returned, in its order; if the request fails, it
   says so instead of guessing.

What discovery reads, by `api`:

| `api` | Request | Fields used |
| --- | --- | --- |
| `openai`, `responses` | `GET <baseUrl>/models` with `Authorization: Bearer <key>` (or `authHeader`) | `data[].id`; `data[].context_length` and `data[].pricing` (`prompt`, `completion`, `input_cache_read`, `input_cache_write`, USD per token) when the provider publishes them, as OpenRouter does |
| `anthropic` | `GET <baseUrl>/v1/models?limit=1000` with `x-api-key` (or `authHeader`) and `anthropic-version` | `data[].id` |
| `codex` | the ChatGPT account's model catalogue | the models the plan includes |

A local server needs no key: set `"auth": "none"` and `"local": true` (any
`api`, `anthropic` included; no auth header is sent), and
`/model` shows "not running" when it does not answer:

```json
{ "providers": { "box": { "title": "Workstation", "api": "openai",
  "baseUrl": "http://localhost:9000/v1", "auth": "none", "local": true,
  "discoverModels": true } } }
```

An Anthropic-compatible gateway uses `"api": "anthropic"` and a base URL
without `/v1`. Claude Code's variables configure the built-in `anthropic`
provider the same way they configure Claude Code: `ANTHROPIC_BASE_URL`,
`ANTHROPIC_AUTH_TOKEN` (sent as `Authorization: Bearer`),
`ANTHROPIC_CUSTOM_HEADERS`, `ANTHROPIC_BETAS`, `ANTHROPIC_MODEL`, and
`ONLYBASH_ENABLE_GATEWAY_MODEL_DISCOVERY` (Claude Code's
`CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY`).

When a provider has no `/models`, turn discovery off and list the models
yourself; these are your settings, not built-in data:

```json
{ "providers": { "old": { "api": "openai", "baseUrl": "https://old.example/v1",
  "apiKeyEnv": ["OLD_KEY"], "discoverModels": false,
  "models": ["model-a", "model-b"], "model": "model-a" } } }
```

Override or remove a built-in with the same keys:
`{"providers": {"openrouter": {"headers": {"X-Title": "me"}}, "xai": {"disabled": true}}}`.

### Fields

| Field | Meaning |
| --- | --- |
| `title` | Display name. |
| `api` | Wire protocol: `openai` (Chat Completions: every compatible server), `responses` (OpenAI's Responses API: the built-in `openai` and `xai`; see [Providers](providers.md#openais-two-apis)), `anthropic` (Messages), `codex` (ChatGPT subscription). |
| `baseUrl` | API root. OpenAI-style roots include the version (`https://host/v1`, `…/v1beta/openai`) and are used verbatim; Anthropic-style roots do not (`https://api.anthropic.com`). |
| `auth` | `apiKey` (default), `optional`, `none`, `chatgpt-oauth`, `aws-sigv4` ([Amazon Bedrock](config-guide.md#amazon-bedrock)) `google-oauth` ([Google Cloud](config-guide.md#google-cloud-vertex-ai)) or `azure` ([Azure](config-guide.md#azure)). |
| `apiVersion` | Azure only: a dated `api-version`, for the older API. |
| `apiKey` | The key itself. Prefer one of the next three. |
| `apiKeyEnv` | Variable(s) holding the key: a string or a list. |
| `apiKeyHelper` | A shell command that prints the key, as in Claude Code, e.g. `"op read op://vault/gw/key"`. Its result is reused for `ONLYBASH_API_KEY_HELPER_TTL_MS` (default 5 min). A top-level `apiKeyHelper` serves the active provider. |
| `authHeader` | Send the key as is in this header instead of `Authorization: Bearer` / `x-api-key` (Azure uses `api-key`). |
| `headers` | Extra request headers. |
| `discoverModels` | `true`: the model list is `<baseUrl>/models` (Codex: the account's catalogue). |
| `model` | The provider's default model. Empty: the first model discovery returns that can hold a conversation; those whose name says embedding, speech, image, moderation and the like are passed over. |
| `models` | Models `/model` offers when discovery is off. |
| `modelPricing` | Prices for this provider's models (see below). |
| `promptCache` | `auto` \| `cache_control` \| `key` \| `off` (see "Prompt caching"). |
| `reasoning` | Whether the model's reasoning is kept and sent back, and which effort levels pass unchanged (see "Reasoning"). |
| `aliases` | Other names that select the provider. |
| `local` | A server on this machine; `/model` shows "not running" when it does not answer. |
| `start` | The command that starts a local server. `/model` shows it, and looks for a server that has one by itself ([Local models](#local-models)). |
| `hidden` / `disabled` | Leave out of listings / remove entirely. |

A key is found in this order: `ONLYBASH_API_KEY` (active provider only),
`apiKey`, `apiKeyHelper`, `apiKeyEnv`, then `auth.json`.

Built-in providers: Anthropic, [Amazon Bedrock](config-guide.md#amazon-bedrock), [Google Cloud (Vertex AI)](config-guide.md#google-cloud-vertex-ai), OpenAI, ChatGPT subscription, OpenCode Zen,
Command Code, Google Gemini, xAI, Mistral, DeepSeek, Groq, OpenRouter,
Together, Fireworks, Cerebras, Moonshot, [Azure OpenAI, Microsoft Foundry](config-guide.md#azure), Ollama, LM Studio,
vLLM, llama.cpp, and a generic `openai-compatible`.

### Headers from a command

A company's gateway may want a token in a header of its own that lives for minutes. `customHeadersHelper`
is a command that prints such headers, as in Claude Code:

```json
{"customHeadersHelper": "/usr/local/bin/gateway-headers.sh"}
```

It prints a JSON object of strings, `{"X-Workspace-Token": "abc123"}`. They go with every request to
the **active provider** (`provider`), for other models of it too. Requests to another provider do not get them, which
in Claude Code they would. A header of the same name in `headers` gives way.

* The command runs again when the headers are five minutes old
  (`ONLYBASH_CUSTOM_HEADERS_HELPER_TTL_MS`, in milliseconds), when a JSON Web Token in them ends within
  30 seconds, and when the provider answers 401 or 403; if it then prints other headers, the request is
  sent once more.
* It fails when it exits with an error, takes over 30 seconds, prints anything else, or sets
  `Authorization`, `Host`, `x-api-key`, `If-…` or `anthropic-…`. After the five minutes the old headers then stay in
  use; in the other cases requests go without, and the command is tried again after 10 seconds. The daemon's log has the
  reason (`onlybash logs`), never what was printed.
* Requests with these headers follow no redirect.
* It counts in your own and the managed settings only. The key itself comes from [`apiKeyHelper`](#add-a-provider).

### Local models

Start Ollama or LM Studio and open `/model`: its models are at the top, and one
Enter switches to one. Nothing has to be set up. The same goes for vLLM and the
llama.cpp server.

| `/model` says | Meaning |
| --- | --- |
| `● running · 4 models` | choose one |
| `● running · no models` | load or download one first, for example `ollama pull MODEL` |
| `○ not running · start: ollama serve` | nothing listens at its address |
| `○ not running: another program has its address` | something answers there, but not as a model server |
| `○ running, but it asks for a key: …` | start with `onlybash --provider vllm`; then the key is sent |

What the daemon does for this, each time `/model` opens and beside it:

- It asks `<baseUrl>/models` at `localhost` or another loopback address, for at most
  1.5 seconds. An address on another computer is never looked at. If you point
  `ollama` at one, it is asked like any other provider you set up.
- It sends no key and none of your headers, follows no redirect and uses no
  proxy. It reads at most 1 MB and leaves out model names with hidden signs.
- It does not look at the start or during a turn.

`"localModelDetection": false` turns it off; a project's settings can turn it
off but not on. The provider you use is asked all the same.

A provider with an `apiKey`, `apiKeyHelper` or `headers` in your settings is one
you set up: it is not looked for, but asked with them.

### Reasoning

Some providers need what the model thought before each reply back in the next
request. OnlyBash knows it of the built-in ones; for others a provider's
`reasoning` block says so, and without it requests carry no reasoning:

```json
{"providers": {"my-deepseek-gateway": {
  "reasoning": {
    "replay": "reasoning_content",
    "efforts": ["low", "high", "max"],
    "off": {"thinking": {"type": "disabled"}}
  }
}}}
```

| Field | Meaning |
| --- | --- |
| `replay` | Unset: as the provider's documentation asks (below). `none`: nothing. For `api` `openai`: `reasoning_content` or `reasoning`, every assistant message carries its reasoning in the field of this name; `reasoning_details` (OpenRouter) and `parts` (Mistral: the content as the list it came as) go back unchanged, to the same model only. `thinking` (`api` `anthropic`): the reply's content blocks go back unchanged, to the same model only, and without any thinking when the entry was edited. Works with servers that do not sign their thinking, such as llama.cpp. |
| `efforts` | The effort levels the provider takes besides `low`, `medium` and `high`: `xhigh`, `max` or [a word of its own](#a-level-of-your-own). With a list, a level that is not in it falls to the nearest one below, and a word that is not in it is not sent. Without one, every level is tried as you chose it. Not for `api` `anthropic`: there the model decides (see "Reasoning effort"). Empty (`[]`), for every `api`: no effort is ever sent. |
| `off` | Request fields that turn thinking off. `Alt+T` sends them (`api` `openai`; a Claude that can do without thinking needs none). With `reasoning_content`, a conversation holding replies without reasoning (from an older version or another provider) is sent with these fields, and without an effort, until those replies leave it (`/compact`, `/clear`). Empty: what reasoning there is goes back, and nothing else changes. |

The built-in `deepseek` provider has the block above. `moonshot`, `together` and
`fireworks` have `reasoning_content`, `cerebras` has `reasoning`, `openrouter`
`reasoning_details` and `mistral` `parts`, as their documentation asks. Every
other provider starts with none, `anthropic` included; with `api` `responses`
the reasoning always goes back. Settings files merge the block field by
field; `"off": {}` clears a lower layer's value.

**A gateway that takes no effort level** answers HTTP 400 and names the field
(`output_config` on `api` `anthropic`, `reasoning_effort` on `api` `openai`).
OnlyBash then sends the request again without it, says so once, and sends that
provider and model none for an hour. When the provider refuses only the level, the
[next lower one](#reasoning-effort) is tried instead. To never send one:

```sh
onlybash config set providers.my-gateway.reasoning.efforts '[]'
```

### Reasoning effort

`/effort high` sets how much the model thinks and keeps it for the model in
use, in your user settings. The level of a turn is the first of:

1. `ONLYBASH_EFFORT_LEVEL` (`auto` or `unset`: no level is sent, whatever the
   rest says);
2. the level chosen with `/effort` in this session;
3. `--effort`;
4. the settings: the highest file that has a level for the model decides, in
   the order at the top of this page, with `--settings` right below managed
   settings. In one file, `modelSettings.MODEL.effortLevel` comes before
   `effortLevel`;
5. none: the provider's default.

`/effort` and `/status` say the level and where it comes from.

Another level can make the provider read the whole conversation again without
its cache; `/effort` [asks first](tui.md#a-change-that-costs) when that costs
something. It is so for Claude models (Anthropic's prompt-caching page: a new
`output_config.effort` can invalidate the cached messages, on some models all of
it) and for OpenAI's, also on Azure, with a ChatGPT subscription and through a
gateway (OpenAI's prompt-caching page: changing `reasoning.effort` can rewrite
the hidden instructions). Other vendors' models are not asked about.

```json
{"effortLevel": "medium", "modelSettings": {"claude-opus-4-8": {"effortLevel": "xhigh"}}}
```

`low`, `medium`, `high`, `xhigh` and `max` go to every model that takes a level. What a
provider takes is known for Claude models and where `reasoning.efforts` lists it;
elsewhere your level is sent as you chose it. If the provider refuses it, the next
lower one that it takes is tried, never a higher one. One line in each conversation says so, and it counts for that
provider, address and model for an hour.

#### A level of your own

Some providers have levels with other names. `/effort minimal` sends `minimal`, word for
word, and saves it for the model as it does `xhigh`. The slider of `/effort` has a place for it, `Custom…`. So do `--effort`,
`ONLYBASH_EFFORT_LEVEL`, `ONLYBASH_SUBAGENT_EFFORT`, `effortLevel`, `modelSettings.MODEL.effortLevel`
and the `effort` of a skill or an agent. It is one word of letters, digits, `.`, `_` and `-`, at most 64, and
does not begin with `-`. A word that is nearly a known level (`hihg`, `med`, `x-high`) is not sent: you are asked whether
you meant that one. If the provider refuses it, OnlyBash says which levels the refusal names and
goes on without one. With a [limit](#a-limit-for-the-effort) it is not sent.

#### Without thinking

`"alwaysThinkingEnabled": false` (**Thinking mode** in `/config`) has the model
answer without thinking first, in every conversation. It is quicker and costs less;
hard tasks turn out worse. `Alt+T` changes it for one session, and
`MAX_THINKING_TOKENS=0` turns thinking off for the conversations started with it, a
positive number on, whatever the setting says. Subagents do as their conversation. It
works where `Alt+T` does ([Interaction](tui.md#interaction)): not with Claude from 5.5 on or
Fable, which always think. A repository can turn thinking off, not on.

#### What Claude thinks

`Ctrl+O` shows what a model thought where the provider sends it. Anthropic sends
nothing by itself for its newer models (Opus and Sonnet from 5 on, Haiku from 5.5
on, Fable). With `"showThinkingSummaries": true` OnlyBash asks for its summary of the
thinking, in the conversations that a person has open and not for `-p`. The model
thinks as much as before and the price is the same. The summary is stored with the
conversation and not sent back. The setting asks for nothing where these words would
turn thinking on, as with Opus 4.8.

#### A limit for the effort

```json
{"maxEffortLevel": "medium", "modelSettings": {"claude-sonnet-4-6": {"maxEffortLevel": "max"}}}
```

`maxEffortLevel` is the highest level that is sent, whoever asks for more: `/effort`,
`--effort`, the variable, a skill or a subagent. In one file a model's own entry
stands in its place (`max`: no limit). Of several files the lowest counts, a
repository's too, so in the managed settings it holds for everyone. `/effort` and
`/status` say what a level runs as. When nobody asks for a level, the limit itself is
sent if the model's default may be above it: for a Claude model from `high` down, for
others from `medium` down. When the provider refuses the limit too and there is no lower level it takes, none is
sent: the model runs at its own default, which may be above the limit, and a line in the conversation says so.

[A level of your own](#a-level-of-your-own) has no place in that order, so with a limit it
is never sent, whoever asks for it: the limit itself is sent in its place.
`/effort`, `/status` and a line in the conversation say so. `max` is no limit here either: it
lets such a level through, unless another file has a lower one.

Upper and lower case do not matter: `LOW` is `low`. A limit is one of the known levels. Another word
stops every turn when it is in the managed settings; in another file it limits nothing, and the start,
`onlybash config check` and `onlybash doctor` say so.

The limit covers:

* the turns of a conversation and of its subagents, with the fallback models too, each with
  its own limit;
* the requests beside them: a summary (`/compact`), the answer about a fetched page, the title, a goal
  check, `/insights`. They ask for no level, so they get the limit itself when it is `low` or
  `medium`, where the model takes a level;
* `ONLYBASH_EXTRA_BODY`: `reasoning_effort`, `reasoning.effort` and `output_config.effort` are left
  out of it when they are above the limit or a level of your own. The rest is sent as it is, and the conversation
  says it once.

It does not cover:

* the provider's own default, where no level is sent: under a limit of `xhigh`, under `high` for a model that is
  no Claude and for the requests beside the turns, and when the model or its provider takes no level;
* other fields of `ONLYBASH_EXTRA_BODY` or of a provider's `reasoning.off` that a server may read as an
  effort, such as a number of thinking tokens;
* a turn that runs already: a changed limit counts from the next one;
* what other programs send, a hook's or a tool's.

`--bare` and `--setting-sources` can leave out the limit of your own and the project's files, never the
managed one.

The settings take `low`, `medium`, `high`, `xhigh` and a level of your own. `max` lasts for one
session: choose it with `/effort max`, `--effort max` or the variable. All
spellings of one Claude model (with a date, `[1m]` or a provider's prefix) share
an entry; other models are matched by their full name. As in Claude Code,
`effortLevel` in your **user** settings is not used for Opus, Sonnet and
Haiku 5.5, Fable 5.2 and newer: save a level for those with `/effort`.

A level the model does not take falls to the nearest one below: `xhigh` runs as
`high` on Opus 4.6. Older Claude models that take no level are sent none, and
neither is a provider that refused one (see above): your level stays saved and
goes to the other models.

New sessions, `-p`, `--bg` and `onlybash agents` follow this order; they read the
settings of the folder they start in, once, at the start. What does not:

* **schedules** and sessions an agent starts (`spawn_session`) run at their own
  `--effort` or `effort`, else at the provider's default; a schedule takes only the known levels;
* **subagents** run at the `effort` of their [definition](agents.md), else at the
  provider's default. A message you send to one carries the variable's level,
  or the one from `/effort` or `--effort`, never a saved one.

The reasoning is stored with its reply in the session's `transcript.json` and
goes only to the provider that wrote it. It counts as context (`/context`).

### Session id headers

Every model request carries the conversation's session id, so a gateway can
tell conversations apart (Command Code's Provider API refuses requests
without one, `session_id_required`, from 2026-12-23):

| Header | Sent to |
| --- | --- |
| `X-OnlyBash-Session-Id` | every provider |
| `X-Session-Id` | every provider (OpenCode's header) |
| `X-Claude-Code-Session-Id` | every provider except `api.anthropic.com` |

The value is the session id (`ses_…`, or the UUID given to `--session-id`).
It stays the same across `--continue`, `--resume` and `attach`; a new
conversation and `--fork-session` get a new one. Subagents and teammates
send the id of the main conversation that spawned them, also for a turn sent
to them from the agents hub. It covers turns, compaction,
`/goal` checks and web search. A header configured under the same name in a
provider's `headers` wins.

### Prices and costs

A run's cost is only shown when its model has a price. OnlyBash looks for
one in this order:

1. `providers.NAME.modelPricing.MODEL`,
2. top-level `modelPricing.MODEL`,
3. the price the provider publishes in `<baseUrl>/models` (OpenRouter style).

```json
{ "modelPricing": {
    "my-model": { "input": 3, "output": 15, "cacheRead": 0.3, "cacheWrite": 3.75 } } }
```

Values are USD per million tokens. Without them, `cacheRead` costs what
`input` does and `cacheWrite` 1.25 times that. Tokens kept for an hour (`promptCacheTTL: "1h"`)
are counted at twice `input`, as Anthropic takes, or at `cacheWrite` when that is more. A price of 0 is a price (a
local model). With none, the summary line leaves the cost out and the
session sheet says "price unknown". Budgets in dollars (`max_budget_usd`) only
bind when a price is known: a run with such a budget and no price goes
ahead, and says once that its spend is not measured.

A run's cost counts every model call made for it: its turns, compactions and
`web_fetch` answers, each at the price of the model that wrote the reply (a
`--fallback-model` has its own). `/compact` and goal checks run between
turns. The cost of a conversation in `/usage` and in the [status line](tui.md#status-line)
counts those too, and its subagents, workflows, title, `/btw` and `/recap`: it is
what the server has added up for the conversation since its first prompt, also
before you resumed it.

#### What was spent

`onlybash usage [--days N | --all] [--project DIR]` and `/usage` add up tokens and
estimated cost per day, project and model of each provider, over all conversations of the server, and
list the ten conversations that cost most. The default is 7
days, today included; in `/usage` press `d`, `w` or `m` for today, 7 or 30 days, or `a` for all, which is shown by
month. `p` counts this project alone, and all again (`--project .` on the command line). The bars compare the
days, or months, by cost. `--json` prints the same figures.

- Subagents, compactions, goal checks, and runs that failed or were cancelled
  count, each once. So does an answer that broke off or that you stopped, with the
  tokens the provider had named by then: the Anthropic protocol names those of the
  prompt at the start, the others mostly none before the end. A git worktree counts as its main checkout.
- **Deleted conversations still count. Runs with `--no-session-persistence`, and
  their subagents, are not counted.** What is kept is the day, the project's path,
  the model and its provider, the conversation's id, tokens and cost, in `~/.onlybash/daemon/spending.jsonl` (PostgreSQL: the
  tables `spending`, `spending_sessions` and `spending_providers`); no title and no text. To start again, stop the daemon and delete the file: it then starts from the
  conversations still stored.
- `onlybash session get ID` says what one conversation has used and cost, all of it.
- What was spent is written about four times a second, so a crash can lose the
  last moment. Each task also keeps what it cost (`spent` in `GET /v1/tasks/{id}`).
- A conversation counts with its subagents, `/compact`, title, goal checks, `/btw` and `/recap`. One
  without a title is listed by its first words. What was spent before the version that keeps
  the id is in the sums, but not in the list.
- A model at two providers is two lines, `MODEL · PROVIDER`. What was spent before
  the version that keeps the provider has a line without one.
- A model without a price is `price unknown`, never 0, and a sum with such a model in it says how many tokens it leaves out. OnlyBash has no list of prices of its own that could grow old. The price is the one in effect
  when the request was sent: setting `modelPricing` later changes nothing before.
- Days before you upgraded come from the finished runs still stored. They have no
  cached tokens, and are listed under the model their conversation uses now.

Some providers charge more at some hours. `peak` holds those rates; one left
out keeps the normal rate. The ids and numbers below are placeholders: copy
the current ones from your provider's pricing page.

```json
{ "modelPricing": {
    "MODEL-ID": {
      "input": 0.66, "output": 1.98, "cacheRead": 0.022,
      "peak": {
        "input": 1.32, "output": 3.96, "cacheRead": 0.044,
        "tz": "UTC",
        "windows": [
          { "days": "mon-fri", "from": "01:00", "to": "04:00" },
          { "days": "mon-fri", "from": "06:00", "to": "10:00" } ],
        "holidays": ["2027-01-01"] } } } }
```

- `days` is a day, a range or a comma list (`mon`, `mon-fri`, `sat,sun`);
  without it the window applies every day.
- `from` is inclusive and `to` exclusive, both `HH:MM`; `to` may be `24:00`.
  A window may not cross midnight: write two.
- `tz` is `UTC` (default) or a fixed offset such as `+08:00`.
- `holidays` are dates in `tz` without a peak.

A request is priced by the time it was sent. `onlybash config check` reports
an entry that is not valid; until it is fixed the model has no known price.

### Short names: `opus`, `best`, `opusplan`

In `--model`, `/model`, the `model` setting and `ANTHROPIC_MODEL` you can write
what Claude Code calls an alias:

| Name | Model |
| --- | --- |
| `opus`, `sonnet`, `haiku`, `fable` | the newest one of that family that the provider lists; with the `anthropic` provider `ANTHROPIC_DEFAULT_OPUS_MODEL` and the like go first |
| `best` | the same as `opus` |
| `default` | what a new conversation starts with |
| `opusplan` | `opus` while the mode is plan, `sonnet` in every other mode, changed as soon as the mode changes; `sonnet` for both when `opus` is not allowed |

The name is looked up for each turn, so a conversation set to `opus` moves to a newer Opus when
the provider lists it. A model whose own name is one of these goes before the
alias, and a provider that lists no such model is sent the name as you wrote it. OnlyBash
builds in no model names; they come from the provider's list, among those that
[`availableModels`](#limiting-the-models-availablemodels) allows. `/model opus`
shows the alias below the models it may stand for.

### Limiting the models: `availableModels`

As in Claude Code, `"availableModels": ["team-*", "model-x"]` limits what
`/model` offers, what agents may be switched to, and what a turn runs on,
whether the model comes from `--model`, a setting or the default. An entry is

* an exact id, or a prefix ending in `*`,
* a Claude family: `opus`, `sonnet`, `haiku` or `fable`,
* a Claude version, which covers what extends it: `claude-opus-5` also allows
  `claude-opus-5-5`, in each provider's spelling. An entry for one version takes
  the place of its family's.

Empty or absent allows every model. A conversation on a model that is not allowed
goes on with the default model, or the first allowed one, and says so once. In
Claude Code the default is left alone until `enforceAvailableModels` is set; here
it never is. A project can only take models away.

`"deniedModels": ["claude-opus-5-5"]` in the managed settings blocks models, also
those that `availableModels` has. `claude-opus-5-0` is Opus 5 alone.

### When the model is not available: `fallbackModel`

`"fallbackModel": ["model-b", "model-c"]` names models of the same provider
to go on with (Claude Code's key). `--fallback-model model-b,model-c` does it
for one session and goes before the setting.

A request that fails is first sent again, after the wait the provider asks
for or a growing one. The wait comes from `Retry-After`, the reset of the limit that is
used up, or the words of the refusal (`Please try again in 6m0s`, `retry after 26 seconds`).
One request with more tokens than the rate allows in a minute (`Request too large for …
Limit 30000, Requested 41000`) is not sent again: the conversation is summarised. When the retries run out, this happens:

| The provider | OnlyBash |
|---|---|
| limits the rate (429) | asks for all agents of the daemon with that key and model in turn: one tries when the wait is over, and for each answer one more. When the retries run out, it ends the turn and says so: the model stays yours. While it waits, the screen says how long, and that Esc stops it; then choose another with `/model` or send the message again |
| fails (5xx), is overloaded (529), or does not have the model | asks the next model of the list, and says `Switched to model-b because … is not available` |
| cannot be reached | ends the turn: the other models would meet the same |
| sends nothing for 10 minutes before its answer, or for 5 minutes in it (`API_TIMEOUT_MS` sets both) | asks the next model of the list at once. Without one it asks the same model once more, then ends the turn and says so; a part of the answer is kept as below |
| breaks off in the middle of an answer, five times | ends the turn and keeps the longest part of the answer, on the screen and in the conversation: send `continue` to go on |
| refuses the key or the request | ends the turn at once, without retries |
| finds the conversation too long | summarises it and asks once more; when that does not help, ends the turn and names the limit |

* An answer that breaks off is asked for again as a whole, and the new one takes
  its place. A command never runs twice for that: commands run only once the whole
  answer has come. An answer that was whole and lost only its end marker counts.
* These rules are the same at a terminal, with `-p` and in the background. A silent
  provider costs the whole time each time, so an unattended run gains
  nothing from more tries. If your gateway holds an answer back until it is
  whole, or a model takes long to load, raise `API_TIMEOUT_MS`.
* The turn stays on the model that answered. Your next message tries your own
  model first.
* At most three models count. `"default"` is the default model, and models
  outside `availableModels` are left out.
* The list of the file that goes first is taken whole; lists are not joined.
* Subagents use the list, too.
* When no model answers, the turn ends and says why for each. Nothing is asked
  again until you send a message.

### `/model`

`/model` in the TUI lists every provider with its models underneath: providers
that are ready first, each one's live model list (when `discoverModels` is on)
or its `models`. Providers that still need a key or a sign-in are collapsed to
one line saying what they need. Type to filter (`/model haiku` starts with a filter), ↑/↓ to select. Enter saves the
provider and model as the default for new sessions (user settings) and applies
them to the conversation on screen; Tab switches the scope to this session
only (or ctrl+s applies to this session only at once), which stores the choice
on the session (`PATCH /v1/sessions/{id}` with `provider` and `model`) without
changing the default. A session's stored model wins over its agent's for its
turns (and survives reattach and restart); the daemon builds and caches one
client per provider.

## Signing in and keys: `onlybash auth`

```sh
onlybash auth                              # what is configured, from where (keys masked)
onlybash auth status                       # the same as JSON, for scripts
# Model providers. For your OnlyBash account: onlybash login (account.md)
onlybash auth login codex                # ChatGPT subscription via OAuth
onlybash auth login codex --device-auth  # always use a device code
onlybash auth login openrouter             # store an API key (asked for; shows as ●●●●)
onlybash auth login openrouter < key.txt   # or read it from stdin
onlybash auth logout openrouter
```

`auth status` ends with exit code 0 when the provider in use has what it needs, else with 1, and
nothing is asked of the provider. Its JSON has `loggedIn`, `authMethod` (`none`, also for a provider that needs no key, `oauth`, `api_key` or
`api_key_helper`), `provider`, `problem` (what is missing), `configDirectory` and the list `providers`; with
`--text` it is the table.

`--key KEY` exists for scripts, but other users of the machine and your shell's
history can see a key on a command line.

**ChatGPT sign-in** works as the Codex CLI's does. It uses OpenAI's Codex
client and these endpoints:

- **Browser:** on a desktop session, OnlyBash opens `auth.openai.com`, which
  redirects back to `http://localhost:1455/auth/callback` (authorization code
  with PKCE).
- **Device code:** on a headless or SSH machine, or with `--device-auth`, it
  prints a code to enter at `https://auth.openai.com/codex/device` from any
  device.

Requests then go to `chatgpt.com/backend-api/codex/responses` with
`store:false`. The access token refreshes itself; a dead refresh token asks you
to sign in again.

For ChatGPT subscriptions, `/model` uses the signed-in account’s live Codex catalog. It shows selectable models in provider priority order. Before you choose a model, a new conversation uses the highest-ranked visible model unless you set an explicit default. Enter in `/model` saves its provider and model together in your user settings for future conversations; Tab (or ctrl+s) applies it to this session only without changing the default. Explicit launch flags and higher-priority settings still apply. Two accounts can see different choices.

## Remote hosts

A run can start sessions on **another OnlyBash server** (a build box, a GPU
machine) and follow them from here: `spawn_session {host: "box", …}`, the
hub, `send_message`, `onlybash attach box:<name>`. Hosts are named in
`remoteHosts`, in the **user** (or managed) settings only: a project's
settings cannot point your agent at a server, so a cloned repository cannot
either.

On the host, run a server with an API token (`ONLYBASH_API_TOKEN=<secret>
onlybash server --addr …`) behind https, or on loopback reached through
`ssh -N -L`. Then, here:

```bash
onlybash remote add box --url https://box.example.com:8443 --allow-spawn --max-sessions 3 \
  --description "build box (x86_64, 32 cores)"
onlybash remote login box        # the host's API token → ~/.onlybash/auth.json (0600)
onlybash remote test box         # ✓ box: ready · version · machine · api 1, and whether a provider is ready there
onlybash remote list             # NAME URL STATUS VERSION MACHINE SPAWN RUNNING
```

| Field | Meaning |
|---|---|
| `url` | The host's API. `https://`, or `http://` only to this machine (an SSH tunnel: `ssh -L 18990:127.0.0.1:8080 box`, then `http://127.0.0.1:18990`). |
| `token` / `tokenEnv` / `tokenHelper` | The host's API token (its `ONLYBASH_API_TOKEN`), inline, from a variable, or printed by a command; else `onlybash remote login`. First found wins. |
| `caFile` | PEM bundle for a host whose certificate a private CA signs. |
| `allowSpawn` | Runs may start sessions there (default `false`: listed, but `spawn_session` refuses it). |
| `maxSessions` | Most sessions started from here running there at once (0: no limit). |
| `defaultProjectDir` | Folder on the host when `spawn_session` names none. |
| `description` | Shown to the model with the host's name. |
| `ssh` | Reach the host over SSH instead of `url` (PRD-013): `user@host` or a `Host` from `~/.ssh/config`. See below. |
| `sshOptions` | Extra `ssh -o` options for an SSH host (`Port=2222`, `ProxyJump=bastion`, `IdentityFile=…`). `ProxyCommand`, `LocalCommand`, `PermitLocalCommand`, `KnownHostsCommand`, `Match`, `Include`, and the control and forwarding options are refused. |
| `install` | SSH host: install onlybash there with the official installer, pinned to this version, when it is missing or too old (default `false`). |
| `binary` | SSH host: onlybash's path there, when it is neither on `PATH` nor in `~/.local/bin`. |

### Hosts you reach only over SSH

```bash
onlybash remote add gpu --ssh me@gpu-01 --allow-spawn            # ~/.ssh/config, keys and agent apply
onlybash remote add lab --ssh me@lab --ssh-option Port=2222 --install
onlybash remote test gpu
#   ssh       ok     me@gpu-01
#   onlybash  ok     v0.8.117 (api 1)
#   daemon    ok     http://127.0.0.1:41233 (pid 5120, v0.8.117)
#   key       ok     read over ssh, kept in memory
#   tunnel    ok     ~/.onlybash/ssh/gpu.sock → /home/me/.onlybash/daemon/api.sock
#   handshake ok     ready · gpu-01
```

**Not from Windows.** Windows' `ssh` lacks the shared connections
(`ControlMaster`) this needs. There,
`onlybash remote test` and every use of an SSH host stop with that reason
before `ssh` is started, and `remote add --ssh` saves the host with a
warning. Use a host with a `url` instead. Linux and macOS are not affected.

No port is opened on the host and no token is typed. On first use the
daemon runs the system `ssh` (always `BatchMode=yes`, so a host that wants a
password fails with a clear message instead of prompting). It shares one
connection between commands (`ControlMaster`, sockets in `~/.onlybash/ssh`,
0700). Over that connection it:

1. Checks `onlybash version --json` there. Missing or too old: it fails
   with the command to run, or, with `install: true`, runs the installer
   pinned to this version (a development build cannot be pinned).
2. Starts or finds your daemon there with `onlybash daemon ensure --json`. One
   that runs another version than the program there makes way as for any client:
   at once when it is idle, else when its work is done.
3. Reads that daemon's control key with `onlybash daemon key`, which prints
   only into a pipe. The key is kept in memory, never written here.
4. Forwards the daemon's loopback port to a Unix socket here,
   `~/.onlybash/ssh/<name>.sock` (0600), with its own `ssh -N -L`.

A dropped tunnel, or a remote daemon that exited when idle or switched to another
version, is set up again
on the next use. The tunnel closes when the host has no mirrored session
and has gone unused for `ONLYBASH_REMOTE_IDLE_MS` (default 15 minutes).
Everything else (spawn, mirrors, notices, `attach box:<name>`, the hub)
works as for a URL host.

The model sees a host's name, description and status, never its URL or
token. Settings are re-read on every call, so a host added while a session
runs is usable at once; note that an agent's shell, which runs as you,
could add one too (outside bypass mode that command asks first). On the host, `acceptRemoteSpawn: false` (or
`ONLYBASH_REFUSE_REMOTE_SPAWN=1`) refuses every remote spawn; the
requesting run is told why. A session started from elsewhere shows
`↳ from <machine>` in the host's hub and `spawned_by.host` in its record.

Locally each remote session is a **mirror** `box:<id>`: listed by `onlybash
session list` (`@box`, with the host's status) and in the hub (`@box`
badge, `⚠ unreachable: <reason>` while the host is down, the footer's
`← 3 agents · 1 on box`). `onlybash rm box:<name>` forgets the mirror and
leaves the session running there; `onlybash rm --on-host box:<name>`
deletes it on the host too.

### Limits on what comes from outside

Whatever another computer or a server sends has a limit, so that it cannot
fill the memory here. Over the limit OnlyBash stops reading and says so.

| From | What | At most |
|---|---|---|
| A remote host | one answer that the daemon reads by itself (turns, events, a result) | 32 MB, 50,000 objects, 1,000,000 values |
| | one answer that a terminal shows (`onlybash attach box:demo`) | 256 MB, 500,000 objects, 5,000,000 values |
| | one event of a stream; one change notice | 8 MB; 1 MB |
| | turns of a session that are looked at | the 200 newest |
| | a session's name, its folder; the text of an error | 200 bytes, 4 KB; 8 KB |
| | notices of one session | 10 one by one, and one more a minute; then [put together](api.md#messages-between-agents-send_message) |
| | what its shell writes over SSH before OnlyBash answers | 1 MB |
| An MCP server | one message; all pages of one list | 32 MB; 64 MB and 100 pages |
| A model provider | one answer: a stream; without a stream | 256 MB; 8 to 32 MB |
| | an error | 1 MB |
| Web fetch, web search | one page; one answer | 10 MB; 4 MB |
| An update | the list of releases; the archive; the program in it | 16 MB; 256 MB; 512 MB |
| A plugin marketplace | a plugin; what git prints | 5,000 files and 64 MB; 64 MB |
| Sign-in (ChatGPT, MCP, account) | one answer | 1 MB, 64 KB for the account |
| A hook over HTTP | its answer | 1 MB |

A repository of a marketplace or a plugin is fetched to a temporary folder
first. That download ends at 512 MB on disk or two minutes, whichever comes
first, and what came of it is deleted.
A clone that another computer asks this one for (`spawn_session` with a git
address) has ten minutes and no limit in size; one that fails is deleted too.

`onlybash doctor` asks all hosts at once, for 10 seconds at most, and says of
each whether it answers, its version and what to do. A host that is switched
off does not count as an issue; a refused token or a wrong setting does.

When the network goes while a session or a message is on its way, the
request is sent again for up to 90 s under the same key, so the host starts
one session or turn. Without an answer by then, the agent is told that it may
have arrived and where to look. A host that cannot be reached at all is
reported at once. Connecting over SSH may take two minutes on a slow line and
goes on between requests. A changed host key is refused: the message gives
the new fingerprint and the way to accept it.

### Pictures and files for a conversation on a host

In a conversation on another computer (`onlybash attach box:demo`) a picture
that you paste and a file that you drop on the terminal are sent there with the
prompt. Before Enter the prompt shows what will go: `[Image #1]` for a picture
and `[File plan.pdf → box]` for a file, whose full path stands above the prompt.
Backspace behind such a mark takes it out as one character, and then nothing is
sent. After Enter the conversation shows the mark and, for each file, its path
and that it was sent.

A terminal writes a dropped file as its path, so a path that you paste by itself
gets the mark too, if there is such a file on this computer. A path without a
mark is text: one that you type or paste among other words, or one that you send
before the mark appears, is a path on the other computer. In some Windows
terminals a dropped file arrives as single keys and stays text; copy its path and
press Ctrl+V there.

What goes is what you saw. If the file has changed since its mark appeared, or a link
leads to another file, it stays here; drop it again. The mark of a link names the file it leads to:
`[File notes.txt (a link to id_rsa) → box]`. The other computer cannot ask for a
file: nothing in its answers makes a mark or sends anything.

These stay on this computer, and OnlyBash says why. For a link, both its name and the
file it leads to count:

* a file that a `Read` rule in `permissions.deny` (or `--disallowedTools`) covers, by the
  settings of the folder that you are in. All files stay if those settings cannot be read.
  An `ask` rule does not stop a file: the mark is the question, and Enter the answer;
* a file that the sandbox, if it is on, hides from commands: by `denyRead` or `credentials.files`,
  or as one of the usual places of keys and sign-ins (`~/.ssh`, `~/.aws` and the others of
  `credentials.preset`). `allowRead` opens one, and public keys (`~/.ssh/*.pub`) go;
* what OnlyBash keeps in its own folder: settings, keys, the history of your prompts, the daemon's files,
  logs and transcripts. Skills, agents, commands, rules, themes, workflows, received files, what an agent made and
  the `.md` files there go;
* folders, pipes and devices, files below `/proc`, `/sys` and `/dev`, and others whose size is not what they hold.

`permissions.blockReadsOutsideWorkingDirectories` does not count here: it limits the agent, and
this file you drop yourself.

The rules go by the file's name and place. A copy of the file elsewhere, or a second
hard link to it, is another file to them.

The picture is kept with the conversation, as here. The file goes to
`~/.onlybash/received/` on that computer, the prompt names it there, and it is
deleted after 30 days. With one prompt go at most 10, each up to 32 MB, together
64 MB. That computer keeps at most 2000 such files and 1 GB. Every conversation on it can read
the folder without a question: on a shared server, those of the others too.

Only you can send a file: a command that an agent runs is refused.

An OnlyBash there that is older, or that shares a database with other servers,
does not take them: a picture is then refused when you paste it, and a file stays
a path while the prompt goes out. OnlyBash says so each time.

## Cluster fabric

Servers that share one Postgres (`ONLYBASH_DB_URL`) and one NATS
(`ONLYBASH_TRANSPORT=nats`, `ONLYBASH_NATS_URL`) form a cluster. Each one
consumes its machine inbox and the inboxes of the sessions it hosts
(PRD-014; `docs/protocol.md`, "Inbox consumers"). Two settings matter:

- `ONLYBASH_FABRIC_KEYS`: the cluster's signing keys. Give each as
  `key_id=base64`, at least 16 bytes (`openssl rand -base64 32`),
  comma-separated, with the signing key first. Every server needs the same
  keys. On NATS the consumers do not start without them, and the log says
  so.
- `fabric.acceptSpawn`: user or managed settings only, default false
  (`ONLYBASH_FABRIC_ACCEPT_SPAWN=1` is the same, for a server without a
  settings file). With it on, another machine may start sessions here with
  `task.delegation.request`. Without it, such a request is refused and the
  requester is told why.

A run on a clustered per-user daemon can then call
`spawn_session(host: "<machine_id>")`. That uses the fabric when the machine
answers on it and no `remoteHosts` entry has that name. The session shows
locally as a mirror `<machine_id>:<id>` (`@<machine_id>`). Its finished turns
come back as notices, `send_message` and `session_status` work on it, and its
full transcript lives on its machine. A `workspace.git.from_local` bundle
cannot go through the fabric; use `project_dir`, `workspace.dir` or
`workspace.git.url`.

## The per-user daemon

`onlybash` (the TUI) and every API command (`agent`, `task`, `session`, …)
talk to **one daemon per user**, as Claude Code's do:

- The first client to need it starts `onlybash server --daemon`. A start lock
  makes sure that two clients starting together spawn only one.
- The daemon listens on a random loopback port. It records `pid`, `version`,
  `url`, `startedAt`, `origin` and `spawnedBy` in `~/.onlybash/daemon.lock`;
  clients find it there.
- Every request must carry the control key from `~/.onlybash/daemon/control.key`
  (0600). An agent runs shell commands as you, so other local users must not
  be able to drive it.
- It exits after `daemonIdleMinutes` (default 60) with no client request and
  no running task. An open TUI polls, so it keeps the daemon alive.
- A client from another build (a new release, or a rebuilt development
  binary, told apart by `buildId` in the lock) replaces the daemon: at once
  when no task or background shell runs in it (`↻ daemon upgraded A → B`),
  otherwise it asks the daemon to exit once nothing runs (`POST
  /v1/runtime/handover`) and prints `⚠ the daemon runs A (this is B) with …
  running; it will switch when idle`. `daemonAutoUpgrade: "prompt"` only
  prints the notice; `"off"` does neither. `onlybash restart`, or
  `/restart-daemon` in the TUI, switches at once. A terminal that is open stays on its
  own version until [`/restart`](tui.md#slash-commands). An `onlybash` that a turn runs
  (a command of the agent, a hook) never switches the daemon: it uses the one that runs.
- Until then the daemon works as always: running turns, questions that wait for
  an answer, workflows and background commands go on to their end, new prompts and
  schedules start. In the first moment in which nothing runs it ends, and the open
  terminals start the installed version and go on with it; a prompt sent in just that
  moment (`503 daemon_handover`) is sent again to the new daemon. A schedule that
  falls due then runs when the new daemon is up.
- A daemon of v0.8.207 or before takes no prompts from the moment it is asked, for
  up to 30 minutes. So it is not asked while something runs, and the next start of
  `onlybash` after that switches it. Its own `onlybash update` still asks it.
- `ONLYBASH_HANDOVER_MAX_WAIT` (such as `2h`) ends background commands that still
  run after that time; without it they are waited for.

```sh
onlybash status     # pid, version, URL, uptime, who started it, what runs and waits
onlybash restart    # pick up a new binary, settings or credentials
onlybash stop
onlybash logs
```

After `sudo onlybash`, files in `~/.onlybash` can belong to root. A daemon that
cannot use them does not start; the message names the file and the `chown` that
gives it back.

The daemon reads the settings files again for each turn: a provider added,
changed or removed there counts from the next turn on, and a running turn keeps
the one it has. While a file cannot be read, the last good settings go on.
Environment variables, `env`, and the settings the daemon itself runs with
(`dataDir`, `transport`, `natsUrl`, `dbUrl`, `executor`, `sandboxImage`,
`sandboxNetwork`, `logLevel`, `logFormat`, `daemonIdleMinutes`,
`agentRetentionDays`, `goalFlow`) it reads when it starts: run `onlybash
restart` after changing one of them (`config set` says so). A ChatGPT session
and `auth.json` keys are re-read on use.
The daemon keeps its conversations (agents with their provider and model,
sessions, tasks, events) in `~/.onlybash/daemon/state.json` (mode 0600),
saved within seconds of a change and on exit, so they survive `restart`,
`update` and the idle exit. Once that file is larger than 1 MiB, what changes
goes into `state.json.journal` beside it until the file is next written whole,
at the latest on exit. A turn that was running when the daemon stopped
is marked failed with the reason; resume the conversation to go on. A
conversation's own file that is damaged, as by a power cut, is mended when it is
opened: what can be read stays, the prompts and answers after it come from the list
above, and a line says that commands and their results may be missing. The damaged
file stays beside it as `transcript.json.bak`. A
damaged list is kept as `state.json.bad-<time>` (and its journal as
`state.json.bad-<time>.journal`), and the list is
[rebuilt](OPERATIONS.md#a-damaged-list-of-conversations). A file that a newer
OnlyBash than yours wrote, or that cannot be read, is left as it is: the daemon does
not start and the command says why. With `dbUrl` set, Postgres holds them instead.

When the disk is full, over quota or read-only, a conversation goes on in
memory, says so once, and is saved by itself when there is room again; no
restart is needed. Until then the daemon does not exit by itself, `onlybash status`
says so, and `onlybash stop`, `onlybash restart` and `/restart-daemon` refuse: with
`--force` the two commands do it, and what is in memory only is lost, as when the
computer stops. A setting, a permission
rule, an approval or a trust answer that cannot be saved is an error, and the
file keeps what it had.

Each conversation runs on the provider and model its agent started with, not
on the current default: a conversation begun on a gateway resumes there
while `"provider"` is `chatgpt`. See
[config-guide.md#several-providers](config-guide.md#several-providers).

To use a server elsewhere instead, set `"server"` (or `--server`,
`ONLYBASH_SERVER`) and `"apiToken"`.

## Updating

```sh
onlybash update --check
onlybash update            # downloads the latest release, verifies checksums.txt, replaces the binary, switches the daemon
```

With `"autoUpdatesChannel": "stable"` `onlybash update` offers the newest release that is at least
a week old; `"latest"` is the default. A repair of a security problem reaches the stable channel a week
later, too: to have it at once, set `"latest"`. `"minimumVersion": "0.8.200"` keeps it from installing
anything older, also with `--force`, which on the stable channel can go back to an older release;
a value that is no version counts for nothing. An administrator's `requiredMinimumVersion` keeps it, too. Both are read from your settings and the managed ones,
which go before yours, not from a repository's. OnlyBash updates only when you ask it to.

Or run the installer again:

```sh
curl -fsSL https://onlybash.uvwx.ai/install.sh | sh
```

An update stops nothing. An idle daemon restarts on the new version at once;
one with running turns or background shells switches after they end, and the
command says so. `onlybash restart` switches now and stops them.
Open terminals stay on the version they were started with and reconnect to the
new daemon. An update without a network, on a full disk or killed half-way
leaves the program you had. It may take as long as it needs over a slow line, and
stops when nothing has come for a minute. A link to the program is followed. On
Windows the old program is moved aside as `onlybash.exe.old` (`.old2`, … while
older ones still run); the next update deletes it. If `onlybash.exe` is missing
after a kill, rename the newest of them back. When another program has the file
open, such as a virus scanner, the update waits up to ten seconds, then says so and
leaves the program you had.

`onlybash update` prints the titles of what changed, at most 40 lines. The
first start of the terminal app after an update, by whatever way, says it once
under the header:

```text
  Updated from 0.8.150: 3 features, 12 fixes, 1 security fix
  /changelog for details
```

This is not said with `-p`, in a pipe, in the agents hub, after a new
installation or after going back to an older version. As in Claude Code, there
is no setting for it. `/changelog` (also `/release-notes`) lists the releases,
marks where your last update started, searches while you type, and opens one
with Enter. `onlybash changelog` prints the same in a shell: since the version
you updated from, or `--since 0.8.120`, `--all`, or one version. All of it is
the CHANGELOG.md of your build and needs no network.

`~/.onlybash/last-version.json` holds the version whose terminal app ran last
and the one before. Without it, or when it is damaged, nothing is said and it
is written again. `~/.onlybash/view.json` holds whether [`/focus`](tui.md#the-focus-view)
is on.

### Going back one version

```sh
curl -fsSL https://onlybash.uvwx.ai/install.sh | ONLYBASH_VERSION=v0.8.155 sh
```

Name the version you want; `onlybash version` shows the one you have. On Windows
take that version's `.zip` from the releases page. Conversations, subagents,
schedules, file snapshots, settings and approvals stay, whether they are in
files or in PostgreSQL. Tried: homes of v0.8.100, v0.8.140, v0.8.170, v0.8.190,
v0.8.199 and v0.8.200 opened by v0.8.201, and one of v0.8.202 by the three before
it; databases of v0.8.60, v0.8.140 and v0.8.190 in both directions; homes of
v0.8.204 in v0.8.203, v0.8.201, v0.8.165 and v0.8.142. Permission modes and rules
hold in both directions. A key in your settings file that the older version does not
know keeps it from starting, and it names the key: take it out, or go forward again
with `onlybash update`. What a newer version noted about a conversation or a schedule
and the older one does not know stays in the file, also when the older one saves it
(from v0.8.208 on; before, an older version dropped it, such as a pin). With
PostgreSQL it is dropped. v0.8.60 kept
its conversations only while its daemon ran, so later versions cannot list
them; what was said is in `~/.onlybash/sessions/ID/memory/transcript.json`.
To be safe, run `onlybash stop` and copy `~/.onlybash` first.
`onlybash update` brings you forward again.

## Deleting old conversations

OnlyBash keeps every conversation until you delete it. This differs from
Claude Code, which deletes them after 30 days by default. To have old ones
deleted, say after how many days:

```sh
onlybash config set cleanupPeriodDays 30
onlybash cleanup --dry-run     # lists what goes, and deletes nothing
```

The daemon then deletes, a few minutes after it starts and once a day, each
conversation that was not used for that many days: its transcript, turns,
events, artifacts, file snapshots and workspace, and those of its subagents.
Prompts you typed that long ago leave the input history too. This cannot be
undone. What was spent (`onlybash usage`) stays, as sums with the
conversation's id; it holds no text. Opening a
conversation in a terminal counts as using it.

These stay whatever their age: a conversation that is open in a terminal, that
has a turn, a background command or a background agent running, a goal, a
goal-max run that is not finished or a schedule, one that waits for a session it
started or wrote to, here or on another host, one that is pinned in the
agents hub (`ctrl+t`), one that runs on another host, and one whose files
cannot be read.

Nothing is deleted

* in the first day after the setting gets a value, so that you can look at the
  list and change your mind;
* while a settings file cannot be read, holds a key that OnlyBash does not
  know, or has a value other than a whole number from 1 on;
* when the clock went back, or a conversation has a date in the future. After
  more than a day without a running daemon, the days in between count only a
  day later, because a clock that jumped ahead looks the same.

The setting counts in your own `~/.onlybash/settings.json` and in the managed
settings. In a project's files it is not used. A change counts without a
restart. The daemon log says how many conversations went, and not which. With a
shared PostgreSQL database each machine deletes only the conversations whose
files it has.

## Deleting what is kept about a project

```sh
onlybash purge ~/work/my-app --dry-run    # lists what goes, and deletes nothing
onlybash purge --all --dry-run            # what is kept about every project; without --dry-run it asks and deletes
onlybash purge ~/work/my-app              # lists it, then asks
```

As Claude Code's `claude purge`, this deletes, for the folder and those below it:

* the conversations last continued there, pinned ones too, with their transcripts,
  logs, file snapshots, workspaces and task lists, those of their subagents, and
  the logs of `--debug` in `~/.onlybash/debug` that tell of one;
* the project's auto memory (a worktree uses that of its repository, which stays);
* the prompts typed there, from the input history;
* your answers about trust in the folder and your decisions about its hooks, so
  that OnlyBash asks again.

Only `y` deletes. This cannot be undone, and it is about this computer only: what
a model provider or another OnlyBash host has stays there. `--interactive` (`-i`)
asks about each item. `--yes` (`-y`) deletes without asking, for scripts; without
it and without a terminal nothing is deleted. `--json` goes with `--dry-run` or
`--yes`. The folder may be gone already.

Without a folder, a terminal lists the projects with conversations, the one used
last first, and you type a number; a script has to name the folder. `--all` is
about everything of that kind on this computer: conversations without a folder,
notes about projects that are gone, and every line of the input history. What
stays for one project (see below) stays for all, and so do settings,
logins and agents.

Nothing is deleted while a session of the project (with `--all`: any session) has a turn, a background command
or agent or a goal-max run going, or is open in a terminal. Close it, or use
`onlybash stop ID`.

Only you can delete. In a command, hook or MCP server that OnlyBash runs, `purge` lists
with `--dry-run` and refuses the rest in every permission mode, bypass included; on
Linux the daemon also checks who sent the request. Before that, the command needs your
approval, as `onlybash hooks approve` does, and auto mode refuses it.

Your home folder counts without the folders below it: name those projects one by one.
A folder above your home folder is refused.

These stay:

* the project's own files, `.onlybash/` with its settings and the worktrees in it included;
* other projects, also one with a similar name. Conversations in a git worktree
  outside the folder are named with the command that deletes them;
* auto memory about the whole of a repository when you name a folder in it, and
  memory that `autoMemoryDirectory` put outside `~/.onlybash`;
* what approved MCP servers were, so that a changed one asks again, and the choice
  of a sandbox: without these OnlyBash would allow more, not less;
* in which projects plugins may run (`onlybash plugin uninstall`);
* schedules (`onlybash schedule rm`), what was spent (`onlybash usage`, which holds
  no text), and the daemon's log and pasted images, which are not kept by project.

OnlyBash follows no link inside its own folder. When, say, `~/.onlybash/sessions` or the
history file is one, that item stays, the rest goes, and the command names what to
delete by hand. After that, or when something else could not be deleted, it ends with
status 1; so it does when nothing is kept about the folder or you say no.

## A secret got into a conversation

A key that you pasted, or that a command printed, went to the model provider with the
next request, and stays in the conversation.

1. **Replace the key** where it is from. Nothing that you delete here takes it back from
   the provider, or from a hook, an MCP server or another host that got it.
2. Delete the conversation and what was made from it: `onlybash purge PATH -i` asks about
   each conversation of the project. Say yes to that one, and to the prompts typed in the
   project if you pasted the key. Its transcript, summaries, command output, subagents,
   file snapshots and debug logs go with it.
3. Look at what `purge` does not take: the project's [notes](#learned-notes) if you said no
   to them; what you exported or copied; a debug log that `--debug-file` put elsewhere;
   images in `~/.onlybash/pasted`; other conversations that got a message or a fork from this
   one; the scrollback of your terminal and your shell's history.

Neither `/compact` nor `/rewind` takes anything out of the files. If the file with the key was in the
project, `.gitignore` keeps it out of later [snapshots](#file-snapshots). Those
of the project's other conversations can still hold it until these are deleted.

## Project memory

When you use the per-user daemon, OnlyBash loads Markdown instructions into
the model's system prompt at the start of each task. User instructions come
from `$ONLYBASH_HOME/{AGENTS,CLAUDE,ONLYBASH}.md` (default
`~/.onlybash`), `~/.claude/CLAUDE.md`, and `~/.codex/AGENTS.md`.
Project instructions come from every folder from the one below the root of the disk
down to the starting directory, in Git or not, the nearest last ([Folders above the
project](#folders-above-the-project)). OnlyBash looks for
`AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md`, `ONLYBASH.md`,
`.onlybash/ONLYBASH.md`, `CLAUDE.local.md`, and `ONLYBASH.local.md`.
Rules for every task are loaded too: the `.md` files in `~/.claude/rules`, after your own
files, and in the project's `.claude/rules` and `.onlybash/rules`, after that folder's
`.claude/CLAUDE.md`, unless their frontmatter has `paths` ([Scoped
instructions](#scoped-instructions)).

**Size.** A file is loaded whole as long as all instructions together stay under
200,000 bytes, about 50,000 tokens or a quarter of a 200,000 token window. A smaller
[`autoCompactTokens`](#context-output-cap-prompt-caching-compaction) lowers that to a
quarter of its window, but not below 48 KiB, and a run with `max_tokens` to its input
budget. For a model with a small window that the provider's list does not name, set `autoCompactTokens`. When there is not
enough room, files up to 40,000 characters come before larger ones, and the most
specific first; the one that no longer fits is cut, and the rest is left out. You are
told so with the first message, on stderr with `-p`, and in `/memory` and `/status`,
with the file, its size and the reason. Files over 40,000 characters are marked as
large there: they are loaded, but every request carries them.

What it costs: 39 kB of instructions are about 9,800 tokens in every request of the
model, at four bytes a token. They are at the start of the prompt, so after the first request
a provider with prompt caching reads them from the cache, at Anthropic for a tenth
of the price.

**From the administrator.** `CLAUDE.md` in the folder of the managed settings
(`/etc/onlybash/CLAUDE.md` on Linux) and the text of `claudeMd` in the managed settings
come before all other instructions. When the room is short, they are placed first. No
setting and no agent file leaves them out; `--bare` and `--safe-mode` start without any
instruction file, these included.

**Leaving files out.** `claudeMdExcludes` lists absolute paths and globs (`**` stands for
any number of folders) of instruction files, rules and [scoped
instructions](#scoped-instructions) that are not loaded. A file behind a link is matched
under both names. The lists of all settings files count together, except a committed one.

**Links.** Your own files may be links, as in Claude Code: the user instructions above, the
rules in `~/.claude/rules`, folders in it and `~/.claude` itself. The link may lead anywhere,
for example from `~/.claude/CLAUDE.md` to `/data/AGENTS.md`. It is not followed, and
`/memory`, the first message, `-p` and `onlybash config check` say why, in these cases:

* On the way is a link that a project can bring along or change, and it leads out of that
  project. This is any link in the project you started in, or in another Git repository. So when
  your home folder is the project, or part of it, your own links must stay in it too. A
  repository that *is* `~/.claude`, `~/.codex` or `~/.onlybash`, or your whole home folder,
  counts as yours while you work elsewhere.
* Outside your home folder another user may write to the file, a link or a folder on the way,
  or owns it. On Windows that is every place outside your home folder.
* It leads nowhere, in a circle, to something that is no regular file or is in `/proc`, `/sys` or `/dev`, or to a file larger
  than 200 kB, or a `Read` rule or the sandbox keeps the file out.

What such a link leads to in the project you work in is that project's word, not yours: auto
mode's check takes it so, and it has the project's limits for [imports](#importing-files). All
worktrees of a repository and its main checkout are one project, with its submodules and the
repositories that lie in it. A link into another repository that lists more than 500 worktrees is
not followed, because it is not known then whether you are in one of them. Without Git, an instruction
file of a folder above the one you started in counts as the project's too, except in your home
folder and above it.

A file of yours in another Git repository, reached by a link or an import, stays your word, but
it imports files from outside that repository only after the same question as the project: who
changes the repository cannot pull in your other files. `/memory` lists them. This does not
apply to a repository that holds `~/.claude`, `~/.codex` or `~/.onlybash`, also where that
folder is a link into it. If only `CLAUDE.md` is a link, to `~/dotfiles/CLAUDE.md` for example,
it applies, for OnlyBash cannot tell your repository from a cloned one. Without an import out of
the repository nothing changes. A repository that you put into `~/.claude/rules` or another folder of settings, without a link,
has the same limits for imports, and auto mode's check does not take its text for your word.
A link that a project itself has as an instruction file may not have a full path or lead out of
the folder.

A file that is there twice, as a link or a hard link, is loaded once. HTML
comments that start a line (`<!-- for maintainers -->`) are left out, unless they
are in a code block.

### Folders above the project

A `~/work/CLAUDE.md` counts for every project in `~/work`, as in Claude Code. `/memory`
lists these files, `/context` counts them, and [`claudeMdExcludes`](#project-memory)
leaves them out, for example `["**/work/CLAUDE.md"]`. Only instructions come from there.
Settings, skills, agents, hooks and `.mcp.json` are found where they were.

* **Imports and rules:** what such a file imports with `@path`, and the rules in
  `.claude/rules` or `.onlybash/rules` beside it, are outside the project. They load only
  after your yes ([Files from outside the folder](#importing-files)). A rule with `paths` loads
  with [the first file it is for](#scoped-instructions); its `paths` count from the folder that
  it stands in. `/memory` lists it. The list in the system prompt does not.
* **Outside your home folder:** a file counts only when nobody else can change it: it and its
  folders belong to you or to root, and no other person or shared group may write there. So a
  `/tmp/CLAUDE.md` is never read. `/memory` and the first message say which files were left out, but do not name rules with `paths` in
  such a folder, which is not looked into. On Windows
  nothing outside your home folder is read, since new folders on a disk are open to every
  user there.
* **Worktrees inside their repository** (`.onlybash/worktrees`, `.claude/worktrees`): the
  files of the main checkout do not count besides the worktree's own copies.

### Importing files

As in Claude Code, `@path` in an instruction file loads that file with it:

```markdown
See @README.md for an overview.
- Git workflow: @docs/git.md
- @Design\ Docs/api.md
- @~/.claude/my-preferences.md
```

* The `@` stands at the start of a line or after a space. A relative path counts
  from the file that has the import; `~/` and absolute paths work. Put a backslash
  before a space. On Windows write forward slashes.
* Imported files can import others, four deep. A file that is loaded already is not
  loaded again, so a `CLAUDE.md` with `@AGENTS.md` costs nothing extra.
* Code spans and fenced code blocks are left alone: write `` `@README.md` `` to
  mention a file without loading it.
* Each imported file counts as an instruction file for the size limits above and
  has room after the file that imports it.
* What cannot be loaded changes nothing in the prompt. `/memory` lists it with the
  reason, such as `missing`; `/context` lists what the last task imported.

**Files from outside the folder.** Someone who can change a project's `CLAUDE.md`
could name any file you can read. So when a project's file imports one from outside
the folder you start in, also through a link, you are asked once for that project,
before the terminal client or `--bg` starts. The question lists the files and is a dialog
like the one about [trusting a folder](#trusting-a-folder): it starts on "No, leave them
out", `↓` and `Enter` say yes, `Esc` decides later. Starting in a subfolder, the rest of the repository is outside too. A yes also covers imports the
project adds later. Without an answer, and after a no, they are left out; `-p` and
the daemon never ask, and `-p` says on stderr what it left out. `onlybash trust` asks
again after a no, `onlybash trust --revoke` forgets the answer. Your own files
(`~/.claude`, `~/.onlybash`, `~/.codex`) import from anywhere without a question,
except that a file of the project, or of another Git repository, that they import has that
project's limits ([Links](#project-memory)).

Some files are never imported, whatever the answer: those that a `Read(…)` deny rule
covers, by the path or by the file a link leads to; those an ask rule covers; those the command sandbox hides; and in OnlyBash's own folder everything
but `.md` and `.txt`.

### Scoped instructions

Instruction files that concern only part of a project load by themselves when a
`bash` command reads or changes a file that they are for, or `view_image` opens one:

| Files | Load with |
| --- | --- |
| `CLAUDE.md`, `AGENTS.md`, `ONLYBASH.md`, their `.local` forms, those in `.claude` and `.onlybash`, and rules, in folders below the starting directory | another file in that folder or below it |
| `.onlybash/rules/**/*.md` and `.claude/rules/**/*.md` with `paths` in their frontmatter, from the checkout root down, those of `~/.claude/rules`, and after your yes those of [folders above the project](#folders-above-the-project) | a file that these `paths` match |

```markdown
---
paths:
  - "db/migrations/**"
  - "src/**/*.{ts,tsx}"
---
```

The text stands behind the result of that command, and you see `Loaded web/CLAUDE.md`
under it. Each file loads once in a conversation, and again after a compaction. One
result gets at most 40,000 bytes of instructions; it names those that had no room, which
load with the next command there. Which files a command uses is read from the command:
[the table](#what-path-rules-see-in-a-command) says what is seen. **Unlike Claude Code**, a file that
a shell command changes counts too, because OnlyBash changes files in no other way. A
script that opens files by itself is not seen: for that the system prompt lists the files.

`paths` (a list or a string with commas; `globs` is read too) are relative to the folder that has the
`.claude` or `.onlybash` folder, and those of your own rules to the starting directory.
`*.md` is for files at any depth, `/*.md` for that folder only, `**` stands for any number of
folders. Braces of one rule may make 1,000 patterns; what goes beyond is taken as it is written.
A rule without `paths` is loaded at the start, or with the other files of its folder. A rules folder counts four folders
deep, with at most 200 files. In a project, links to folders, and links with a full path or out
of the project, are not followed; `/memory` names them. For those in `~/.claude/rules` see
[Links](#project-memory).

Folders ignored by Git, those named `vendor`, `node_modules`, `third_party` or with
a dot in front, and other repositories in the project are left out, and so is what
`claudeMdExcludes` or a `Read` rule in `deny` or `ask` names. The list in the prompt takes at
most 4 KiB, and at most an eighth of the memory limit; its last line then
says how many files are missing and how to find them. Set `instructionIndex: false` in any settings file to turn the
list off; the files load all the same. A project without such files has the same prompt as before.

### Learned notes

The agent keeps notes for future sessions with the tool `auto_memory`, as Claude Code's
auto memory: what you prefer, how you corrected it, decisions, where to find things. They are in
`$ONLYBASH_HOME/projects/<project-path-hash>/memory/`:

```text
MEMORY.md             the index, one line for each note
user_role.md          a note
feedback_testing.md   another one
```

Every session starts with the first 200 lines or 25 KB of `MEMORY.md`, whichever comes first.
The agent reads a note only when it needs it. A note begins with its `name`, `description`,
`type` (`user`, `feedback`, `project` or `reference`) and `modified`, the time it was saved. A file saved with the
tool has at most 25 KB. To the agent the notes are context, not instructions: put strict rules in an
instruction file.

Near the limit of the index, and over it, the agent is told to shorten it. Over it the start and `/status`
tell you too.

All worktrees and folders of a repository share the notes of its main checkout. Before, each
worktree had its own `MEMORY.md`. The next start in such a worktree moves that file, as it is, to the shared folder as the note
`worktree-<folder>`, with a line in the index. The worktree of a pull request keeps notes of its own, because
somebody else's code is in it, and so does a folder that only claims to be a worktree.

A save needs your permission as an edit does. It replaces only the version that the agent has read, so that two
sessions do not overwrite each other. Links out of the folder are not followed.

In `onlybash chat`, `/memory` lists the active files, then the scoped ones
under **For some files (load when one is used)**, and opens the selected
file in `$VISUAL`, `$EDITOR`, or the system fallback (`vi` or Notepad).
The notes are listed below `MEMORY.md` with their kind and time; `d` twice deletes one and its line in the index.
Press Tab to focus **Auto-memory** and Space to toggle it. This writes `autoMemoryEnabled` in the current folder's
`.onlybash/settings.local.json`. Set `autoMemoryEnabled: false` in settings
or set `ONLYBASH_DISABLE_AUTO_MEMORY=1` to disable learned notes. User or
managed settings can set `autoMemoryDirectory` to an absolute parent
directory for the per-project folders. Instruction and setting changes take
effect on the next task. Saved notes are visible at the next model call.

## File snapshots

Before and after each of your turns, OnlyBash records the project's files, so
`/rewind n files`, `/rewind n both` and `/rewind undo` can put them back
however they were changed, `bash` included. The setting is `fileSnapshots`
(default `true`; Claude Code's `fileCheckpointingEnabled` is read as it, and
`ONLYBASH_DISABLE_FILE_CHECKPOINTING=1` turns it off). A project's own
settings files count, so a repository can opt out.

- **Your repository is only read.** Snapshots live in a separate git
  repository, `snapshots/<id>.git` in the data directory. Your `.git` is never
  written and your hooks, filters and git config never run.
- **Only files the rewound turns changed are touched.** A file that also
  changed afterwards, between those turns, or while another conversation
  worked in the project is a conflict: it stays as it is unless you choose to
  replace it. What is replaced is saved first, and `/rewind undo` brings it
  back. If it cannot be saved, nothing is restored.
- **A change you make while a turn runs looks like the agent's.** It is
  listed in the preview, and `/rewind undo` brings it back.
- **Not covered:** files git ignores (`.gitignore`, `.git/info/exclude`, your
  `core.excludesFile`), nested repositories and submodules, files over 10 MB,
  files that cannot be read, permissions other than the executable bit,
  hard links, empty folders, and anything outside the project folder. It is
  not a backup.
- **What tools make is not counted either**, also where no `.gitignore` names it: `__pycache__`, `*.pyc`,
  `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `node_modules`, `.DS_Store` and `Thumbs.db`. Files of such a
  name that git tracks are covered as any other, and `!node_modules/` in `.gitignore` brings a rule back.
- **No snapshot is taken** without git, for `/`, your home folder or a folder
  that contains the data directory, for a project of more than 100,000 files,
  and when more than 10,000 files or 100 MB changed at once (a first snapshot
  of a folder without git counts all of its files). When one takes longer than
  5 s, as the first of a very large project can, the turn goes on without it,
  and one is taken in the background (up to 2 minutes); later turns have
  snapshots again once that worked. After that failed, or happened more than
  three times, snapshots of the project are off until the daemon restarts.
- **You do not wait for the snapshot after a turn**: the prompt is free as soon
  as the answer is whole. The next prompt's first tool call, `/rewind` and
  `/diff` wait for it. A file you change in between counts as edited by you.
  Should the daemon be killed in that moment, `/rewind` names the turn's files
  and asks before it puts them back.
- **A turn never fails because of a snapshot**, not even on a full disk. You
  are told once per project and reason, and `/rewind` gives the reason.
- **They hold copies of your files**, untracked ones that are not ignored
  included, such as a forgotten `.env`. The folder is private to you.
  Deleting a session drops its snapshots; their contents leave the disk with
  the store when it was the project's last session, else at the next clean-up
  while the daemon is idle.
- **Old snapshots are removed by number and size, never by age:** the newest
  100 turns of a session are kept; a project over 1 GB loses its oldest turns,
  an eighth at a time, until it fits (its newest turn stays); all projects
  together over 5 GB lose the oldest turns of any. Sizes are checked every 10
  minutes while nothing runs, and before an idle daemon exits. `/rewind` says
  when a prompt's snapshot is gone; the conversation can still be rewound.

Unchanged files are borrowed from your repository's object store instead of
copied. If you rewrite history and run `git gc --prune=now`, the old content
of such a file can be gone; `/rewind` then says so and leaves the file.

## Context: output cap, prompt caching, compaction

All three are read before every run, so a change reaches a running daemon
without a restart.

**Output cap.** Each reply may use up to `maxOutputTokens` (default
`128000`; `ONLYBASH_MAX_OUTPUT_TOKENS` overrides it, as
`CLAUDE_CODE_MAX_OUTPUT_TOKENS` does in Claude Code). When a model's own
limit is lower, its error names that limit: the request is sent again with it,
a line says so, and for an hour later requests to that model use it from the start
([What refusals teach](providers.md#what-refusals-teach)). Anthropic replies
are streamed, so a long reply is not cut off by a request timeout.

An answer that reaches the cap, or that the provider's content filter or the
model's safety rules stop, ends the turn with an error that says which it was
and what to do: `continue` asks for the rest, `/rewind` goes back to before the
message. The text so far stays in the conversation. With `-p` it is printed, and
the exit code is 1. A subagent's text goes to its parent with a word on it.

**Prompt caching.** The conversation id is the cache key, and each
provider gets the hints it understands:

| Provider | What is sent |
| --- | --- |
| Anthropic | `cache_control` on the system prompt, the last tool, and the two newest messages (4 breakpoints, as Claude Code does). |
| OpenRouter, OpenCode Zen, Command Code | `cache_control` on the system prompt and the two newest messages' text parts. |
| OpenAI, Azure | `prompt_cache_key`; with `promptCacheTTL: "1h"` or `"24h"` also `prompt_cache_retention: "24h"`. |
| ChatGPT subscription | `prompt_cache_key`, as the Codex CLI does, and `prompt_cache_retention` when a longer TTL is set. |
| xAI | the `x-grok-conv-id` header. |
| Others (Gemini, DeepSeek, Groq, Mistral, local servers…) | nothing: they cache prompt prefixes automatically. |

Cache hits are read back from every shape the providers use, for both
streamed and whole-body responses: OpenAI's
`prompt_tokens_details.cached_tokens`, DeepSeek's `prompt_cache_hit_tokens`
(and similar hit/miss counts), the Responses API's
`input_tokens_details.cached_tokens`, gateways' `cache_read_input_tokens`
and `cache_creation_input_tokens`, and Anthropic's usage. Hit tokens are
reported as cached input, not billed twice; writes are tracked in the
meter too.

A provider's `"promptCache"` (`auto` \| `cache_control` \| `key` \| `off`)
overrides that choice, e.g. for a custom gateway. `DISABLE_PROMPT_CACHING=1`
(Claude Code's variable) or `"promptCaching": false` turns caching off, and the start warns about the variable;
`promptCacheTTL: "1h"` (or `ONLYBASH_PROMPT_CACHE_TTL`) requests the longer
cache; `"24h"` asks OpenAI and the Responses API for extended retention
(Anthropic uses its own 1h maximum). While the cache lasts, `/model` and
`/effort` [ask before they lose it](tui.md#a-change-that-costs). `ENABLE_PROMPT_CACHING_1H` and
`FORCE_PROMPT_CACHING_5M` (Claude Code's variables) choose it from the
environment. Cache reads and writes are reported in usage and priced with
the model's `cacheRead` / `cacheWrite` [prices](#prices-and-costs), those kept for an hour at twice `input`.

**Compaction.** `/compact [instructions]` summarises the conversation now, also
as `onlybash -c -p "/compact"`;
`/autocompact [on|off|<tokens>]` toggles automatic compaction at
`autoCompactTokens` (Claude Code's `autoCompactWindow`;
`ONLYBASH_AUTOCOMPACT_TOKENS`, `off` disables). Claude Code's variables
work as there: `DISABLE_AUTO_COMPACT`, `DISABLE_COMPACT` (no compaction,
`/compact` included), `ONLYBASH_AUTO_COMPACT_WINDOW` and
`ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE`. A request a provider rejects as too
long is compacted and retried either way.

`/autocompact 300k` saves the window for the model in use, as in Claude Code, in `modelSettings.MODEL.autoCompactWindow`;
`autoCompactTokens` is the one for all other models. In one file the model's own goes first, and the
highest file with either decides.

The window is what a conversation has; compaction starts 33,000 tokens
before it is full, as in Claude Code: at 367,000 with the default of 400,000, at
967,000 with `/autocompact 1m`. A window below 165,000 leaves a fifth instead. `ONLYBASH_AUTOCOMPACT_TOKENS`
and the percentage name the size itself.

When the provider's list of models says how large a model's context window is
(Anthropic, OpenRouter and many gateways do), a larger setting counts as that
window: a model with 200,000 tokens compacts at 167,000, whatever the setting
says. `/context` shows the model's window and where compaction starts. A model's window below 32,000
tokens, or one that is not known, changes nothing. `ONLYBASH_DISABLE_1M_CONTEXT=1`
counts every window as 200,000 tokens at most. A model that the list calls
retired is not offered.

With `"compactMethod": "warm"` (or `ONLYBASH_COMPACT_METHOD=warm`; default
`text`), automatic compaction sends the conversation exactly as the next turn
would and asks for the summary at its end, so a provider with a prompt cache
bills most of it as cached input. Tools the model calls in that reply do not
run. The usual request, the conversation as clipped text, is used for
`/compact`, for a request that was too long, when caching is off, when the
last reply is older than the cache (5 minutes, or 1 hour with a longer
`promptCacheTTL`) or came from another model, and when the warm request
fails; both attempts are then paid for.

`"compactKeepTokens": 20000` (or `ONLYBASH_COMPACT_KEEP_TOKENS`; default `0`)
keeps about that much of the newest conversation word for word after the
summary, at most half of `autoCompactTokens`. A tool result is only kept with
its call. A request that was too long keeps nothing.

A prompt of yours that has no answer yet stays word for word when the
conversation before it is summarised for it, unless the prompt itself is what
takes the room. An earlier summary is read whole by the next one. A summary has
room for 20,000 tokens; one that is cut off at the output limit is asked for once
more, shorter, and if that is cut off too it ends with a line that says so.

What a summary must not leave out can stand in an instruction file, as in Claude
Code: a section `# Compact instructions` of `CLAUDE.md` or `AGENTS.md` goes with
every request for a summary, up to the next heading of its level.

After the summary these stand word for word, and go on through later summaries:

* the plan you approved last, with its first 20,000 characters;
* the instructions of the skills and commands that were used, the newest text
  of each: 20,000 characters (about 5,000 tokens) of one and 100,000 of all with the plan,
  as in Claude Code, the newest first. A skill that is cut or has no room is named with its
  folder, and the model is told to load it again before it goes on with its work;
* the names of the five files that changed last, of those that commands in the
  conversation named: what is in them has to be read again;
* a line for each background command, agent and workflow that still runs, so
  that none is started a second time.

`CLAUDE.md`, rules, the task list and the skills on offer are no part of the
conversation and are always there. Not carried over is the content of files that were
read.

A request that the provider refuses as too long is summarised and sent once
more, in the terminal, with `-p`, in a subagent and on a
[fallback model](#when-the-model-is-not-available-fallbackmodel) that reads less
than your own. The summary is made by the model that refused, from the
conversation as text, half of it if that is too long as well. When the
request is still too long, the turn ends and says the limit.

An automatic summary has to make room, so there the plan and the skills also take at most half of the
conversation, and half of what `autoCompactTokens` has beside the instructions and tools; a quarter of the
conversation when the provider refused it as too long. The skill used last is then cut and not dropped.

A summary that would not make the conversation smaller is refused and the
conversation stays as it is, such as one that is little more than the skill just loaded. When the context is full again within two requests
of a summary, three times in a row, the turn ends and says what takes the room:
each round costs a summary, and none would help. After a failed automatic compaction the run tries
again once the context has grown by a tenth of `autoCompactTokens`.

## Limits: execution, workflow and safety bounds

OnlyBash imposes **no implicit run budget**. A task's tokens, cost, turns
and wall time are unlimited unless you configure a limit, and goal-max
phases no longer impose their own per-phase turn caps. Explicit limits and
the safety/resource bounds below remain in force.

### Execution limits (opt-in)

An agent's `execution` object, a submitted task's `execution` override or the
CLI flags can cap a run. `0` (the default for every limit) means unlimited.

| Field | Meaning |
| --- | --- |
| `execution.mode` | `guided`, `adaptive` or `autonomous` |
| `execution.max_runtime` | Wall-clock seconds; `0` unlimited |
| `execution.max_budget` | Spend in USD (with model pricing); `0` unlimited |
| `execution.max_tokens` | Total input + output tokens; `0` unlimited |
| `execution.max_turns` | Model turns in the task; `0` unlimited |
| `execution.max_tool_output` | Per-tool result cap in bytes; default `65536` (64 KiB) |
| `execution.approval_policy` | `never`, `sensitive` or `always` |
| `execution.unlimited` | Clears tokens, cost, turns and wall time for the task (subagents use this) |
| `execution.permission_mode` | Optional per-run Claude Code permission mode |

Precedence is fixed in `internal/runtime/loop.go` (`effectiveExecution`):
start from `core.DefaultExecutionConfig` (all run limits `0`, per-tool cap
64 KiB), merge positive fields from the agent, then the task, then the
run/submission config. If the task is `unlimited`, all four run limits are
cleared after the merge; otherwise `ONLYBASH_MAX_TURNS` lowers a zero or
higher `max_turns` (never an unlimited task, and never raises a tighter
limit). A limit is never inferred from a missing field or a phase.

#### Budgets

`defaultSessionBudgetUsd` in your settings limits what a conversation may cost
when nothing else does. The first of these that is set holds, alone:

1. the turn's own budget: `--max-budget-usd` in print mode, or
   `execution.max_budget` of a task,
2. the agent's `execution.max_budget`,
3. `defaultSessionBudgetUsd`.

The first two limit one turn, with its subagents and workflows at any depth, also
when these work on after it; a turn that the daemon starts because one of them has
ended has the budget again. With several messages on stdin (`--input-format
stream-json`) `--max-budget-usd` is for all of them together. The default is for the
whole conversation: all its
turns, also failed ones, with their subagents, workflows, `/compact`, goal checks, `/btw` and `/recap`. With
`--max-budget-usd` and an agent's budget the CLI sends the lower one. A session
that an agent started with `spawn_session` is a conversation of its own.

At 80% you see one warning, also for a turn's `max_tokens` and `max_runtime`; the
model is not told of it. `/status` shows the budget of conversations. Beyond the limit the turn
fails with `budget exceeded` and says how to go on: `continue` is a new turn with the
turn's budget again, and a conversation at its limit goes on when you raise the setting.
The check follows each reply, so the last one can go beyond the limit. With many agents
at work, only as many ask the model at once near the end as still fit: a request counts
with what the dearest of the last replies cost. The rest wait for a
reply, and one always goes. When none has come or begun for two minutes, as with a provider that is
silent, one more goes. Subagents of
the turn, in the background too, stop at once, also in the middle of a command or a
reply, and no new one asks the model. The agents of a workflow stop at their next
reply. A model
without a price costs nothing here, and you are told.
Turns from before this version do not count.

A project's settings file can lower the default, not raise or lift it, and cannot
set the command. `budgetExceededCommand` runs when any limit of a turn (dollars,
tokens or time) ends it, on the machine of the daemon, for at most 30 seconds. It
gets the turn as JSON on stdin: what `GET /v1/tasks/{id}` says of it, such as
`task_id`, `session_id`, `error`, `spent` and the prompt (`input`), with `provider`
and `model`.

User-facing ways to set them:

| Surface | Behaviour |
| --- | --- |
| `onlybash agent create --max-budget` / `--max-runtime` | Default `0` (unlimited); positive values are sent as `max_budget` / `max_runtime` |
| `onlybash agent get` | Prints `0` as `unlimited` |
| `onlybash -p` / `onlybash chat --print --max-turns N` | Explicit turn cap; a run that hits it ends `error_max_turns`; omitted = unlimited |
| `onlybash -p` / `onlybash chat --print --max-budget-usd` | Explicit cost cap for print mode; omitted = unlimited |
| `settings.json` `defaultSessionBudgetUsd` | Cost cap of each conversation without another budget; omitted = unlimited |
| `ONLYBASH_MAX_TURNS` | Caps turns when no tighter/unlimited setting applies |
| `settings.json` `maxOutputTokens` | Per-reply output cap, default `128000` (`ONLYBASH_MAX_OUTPUT_TOKENS`) |
| `settings.json` `autoCompactTokens` | Window for compaction, default `400000`, which starts it at 367,000 (`ONLYBASH_AUTOCOMPACT_TOKENS` / `autoCompactWindow`) |

A provider that reports a lower output limit than `maxOutputTokens` is
retried at the model's limit, and later requests remember it
(`internal/runtime/outputcap_test.go`).

### Workflow limits

Goal-max phases have **no turn cap of their own**. A phase task receives the
agent's (or session's explicit) execution config unchanged. The workflow
driver does have deliberate behaviour limits for progress, not run caps:

| Limit | Value | Meaning |
| --- | --- | --- |
| Goal-list size | 1000 goals (`limits.maxGoals`) | Maximum live goals in a run |
| Goal text | 4096 characters (`limits.maxGoalTextChars`) | `finalize_goals`, add/edit, append/insert |
| Summary / notes / evidence | 16384 characters | Per goal/run record |
| Goal files | 256 paths × 1024 characters | Per implementation/verification record |
| Control reason | 2048 characters (`limits.maxReasonChars`) | Skip/postpone/bring-forward reason |
| Stored receipts | 128 (`limits.maxReceipts`) | Older receipts are trimmed |
| Idle attempts | 5 per phase visit (`maxPhaseAttempts`) | Tasks that end without a transition and ran no tool |
| Working attempts | 15 (3 × idle limit) | Tasks that ended after tools ran |
| Continues | 3 | Times "Keep trying" may refill a phase's attempt budget |
| Give-up question | 15 minutes | Unanswered question fails the run in a resumable state |

The names in brackets are keys of `goalFlow` in the [settings](#settings-files),
which change the value; the example there has the highest each may be.
`onlybash config check` names one that is out of range. A phase cannot have a turn
limit of its own. See `docs/tui.md` and
`docs/api.md` for the give-up flow.

### Safety and resource bounds

These bounds protect the daemon and the model context; they are not run
budgets. Environment overrides are listed in [env-vars.md](env-vars.md).

| Bound | Value / override |
| --- | --- |
| Per-tool result payload | Default `64 KiB` (`execution.max_tool_output`); of a command, its stdout and its stderr, each |
| Local sandbox command timeout | Default `30 s` when none is given (`defaultTimeout`) |
| Runtime bash default timeout | `120 s`; `BASH_DEFAULT_TIMEOUT_MS` overrides; `BASH_MAX_TIMEOUT_MS` caps a requested timeout. The command then goes on in the background |
| Background command in a run that nobody attends (`-p`, scheduled, the API without `interactive`) | `30 min`, `10 min` with `-p "prompt"`, or the call's `timeout_seconds` up to `2 h`; `BASH_DEFAULT_TIMEOUT_MS` and `BASH_MAX_TIMEOUT_MS` raise them |
| Bash output kept | Per-tool cap; `bashOutputMaxChars` in the settings goes before `BASH_MAX_OUTPUT_LENGTH`, and that before the cap |
| Background shell lifetime / live log | `24 h` / `1 MiB` |
| Model request timeout | `10 minutes` until the answer begins (`API_TIMEOUT_MS`, `0` for no limit); then 5 minutes of silence, or `API_TIMEOUT_MS` if you set it |
| Model request retries | `9` retries of a refused request or a failed connection, `4` of a broken response stream (`ONLYBASH_MAX_RETRIES`), `1` when nothing came for the request timeout, none then with a fallback model; at most `5 min` of waiting in all (`ONLYBASH_MAX_RETRY_WAIT_MS`). An error that its code or HTTP status calls final (bad request, sign-in, plan limit, no credit, prompt too long) is not sent again, whatever its text says |
| Model reply output cap | `128000` tokens (`maxOutputTokens`, `ONLYBASH_MAX_OUTPUT_TOKENS`); provider lower limits remembered |
| Auto-compaction threshold | `367000` tokens, which is 33,000 before the window of `400000` or the model's own, if that is smaller (`autoCompactTokens`, `ONLYBASH_AUTOCOMPACT_TOKENS`) |
| Memory prompt files | `200,000` bytes together (`memory.MaxPromptBytes`), less with a smaller `autoCompactTokens`; the index of auto memory `25 KiB` or 200 lines (`memory.MaxNotesBytes`, `memory.MaxNotesLines`) |
| Emergency transcript input guard | `max_tokens / 4` bytes when `max_tokens` is set; disabled when unlimited |
| `transcript` prune default | `32 KiB` |
| Delegation depth | Default `3` (`ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH`) |
| Subagents at once | `64` for each conversation, `32` with 4 GB of memory or less (`ONLYBASH_MAX_CONCURRENT_SUBAGENTS`); without those of workflows and teammates |
| Delegated child answer | `64 KiB` |
| `ask_user_question` | At most 4 questions, 2–4 options each, 12-character headers |
| `todo_write` list | At most 100 items |
| Structured output | `5` answers without the form of the schema, then the run fails (`MAX_STRUCTURED_OUTPUT_RETRIES`) |
| Web fetch | `10 MiB` read, `100 KiB` text to the model, `10` redirects, `30 s` timeout, `15 min` cache |
| MCP startup timeout / a prompt's wait for it / tool timeout / output | `30 s` (`MCP_TIMEOUT`) / `5 s` (`MCP_CONNECT_TIMEOUT_MS`) / unbounded unless `MCP_TOOL_TIMEOUT` or the server's `timeout`; [5 or 30 minutes without a sign of life](skills-and-mcp.md#how-long-a-server-may-take) / `25000` tokens (`MAX_MCP_OUTPUT_TOKENS`) |
| MCP JSON-RPC message | `32 MiB` |
| Skill listing | `16000` characters; every name is in it, the longest descriptions are shortened to fit |

A run's `unlimited` execution removes tokens, cost, turns and wall time; it
does not remove these per-call safety bounds, permissions or sandbox rules.

## Permissions

The `permissions` block is Claude Code's:

```jsonc
{
  "permissions": {
    "defaultMode": "auto",       // auto | default (= manual) | acceptEdits | plan | dontAsk | bypassPermissions
    "allow": ["Bash(npm run test *)", "Bash(go test:*)", "WebFetch(domain:pkg.go.dev)", "mcp__files"],
    "ask":   ["Bash(git push *)"],
    "deny":  ["Read(./.env)", "Read(./secrets/**)", "Edit(.github/**)", "Bash(rm -rf *)"],
    "additionalDirectories": ["~/notes"],
    "disableBypassPermissionsMode": "disable",
    "disableAutoMode": "disable",
    "denyInsteadOfPrompting": false
  }
}
```

* **Rules.** Deny wins over ask, ask over allow. A deny rule refuses in
  every mode, bypass included; an ask rule prompts in every mode
  that can ask, bypass included, and where nobody can answer (`-p`, `dontAsk`) the call
  is refused with the name of the rule; an allow rule runs without a prompt (plan mode still makes no
  changes, see [Plan mode](#plan-mode); [dangerous removals](#dangerous-removals) ask anyway). Forms: `Bash` / `Bash(cmd)` / `Bash(prefix *)` / `Bash(prefix:*)`;
  `Read(path)` (the `view_image` tool), `Edit(path)` (every file change) and `Write(path)`, with
  gitignore-style paths (`./x` and `/x` from the project, `//x` absolute,
  `~/x` home, `*.key` at any depth, `dir/**`); `WebFetch(domain:host)`
  (`*.host` for subdomains); `WebSearch`; `mcp__server`,
  `mcp__server__tool`. A compound command (`a && b`) is allowed only when
  every part is allowed or read-only, and denied when any part is denied:
  `Bash(git push *)` does not cover `git push o; rm -rf x`,
  `git push o & rm -rf x` or `git push $(rm -rf x)`. Separators inside
  quotes are text. A rule without `*` covers exactly the command it spells
  out. "Don't ask again this session" covers the programs it names, and a
  `cd` to a folder of the project in front of them; the daemon forgets it when it
  stops.
  For a program that reads (`rg`, `sort`, `find`, `sed`, `git log` …) that is only
  its use with options known to be harmless: after "`rg` commands",
  `rg --pre=./x foo` asks again. So do options of `tar`, `git fetch`, `git push` and
  `go` that name a program to run. A line that already has such an option, or a
  word that may become one (`rg foo *`), can be allowed as exactly this line. So can
  what runs its arguments (`env`, `sudo`, `watch`, `xargs` with options);
  `timeout 60 go test ./a` is allowed as `timeout go test`, and `git -C web log` as
  just that, in that folder.
  **What a rule with `*` leaves out**, as in Claude Code: `Bash(find *)` does not
  cover `find` with `-exec`, `-ok`, `-delete`, `-fprint`, `-fls` or `-files0-from`, and no rule with `*`
  covers `watch`, `setsid`, `ionice` or `flock`. In OnlyBash it also leaves out
  `--upload-pack`, `--receive-pack` and `--exec` of `git fetch`, `git push` and their like. Write a rule
  for the exact line instead: `Bash(find build -type f -delete)`. Other rules cover
  every option: `Bash(rg *)` also allows `rg --pre=./x`.
  **Saving a rule from the prompt.** `Yes, and don't ask again in this project`
  adds an allow rule to `.onlybash/settings.local.json`; the line below it
  shows the rule and the file. For `go test ./...` it is `Bash(go test:*)`,
  for `cd web && go test ./...` it is `Bash(cd web && go test:*)`. A
  program without a subcommand, and a subcommand that runs or installs whatever it
  is given (`go run`, `npm exec`, `npm install`, `docker run`), is saved exactly as
  written. `Bash(npm run:*)` allows every script in `package.json`, also one the
  agent writes later. The choice is missing when a rule cannot say what you see
  (`*`, `$(…)`, several lines), for destructive commands, commands outside the
  sandbox and file edits, and when git tracks `settings.local.json`. Edits can be
  allowed for the session only. `/permissions` lists and removes saved rules.
  **Read-only commands** (`ls`, `cat`, `git status` …) run unasked in every
  mode unless an ask rule names them (`Bash(cat *)`, or `Read(.env)` for `cat .env`;
  "don't ask again" then covers the program, or for a `Read` rule that exact command), but only as the program of that name outside the project. `./ls`, a
  path other than the one the plain name leads to, or a name that your `PATH`
  leads into the project (`node_modules/.bin`, `.venv/bin`) is an unknown
  command, and so is one after a variable that may change what runs:
  `PATH=. ls` or `GIT_PAGER=./x git log`. Only variables such as `LANG`,
  `LC_*`, `TZ`, `NO_COLOR`, `GOOS` and `GIT_PAGER=cat` may stand before it.
  Their arguments count too. Of programs that can start another program or write
  a file (`rg`, `sort`, `find`, `sed`, `awk`, `git`, `go` …) only options known
  to be harmless run unasked, so `rg --pre=./x`, `git grep -O./x`,
  `sort -o out f`, `sed '1e ./x' f` and an option OnlyBash does not know ask.
  So does a word of theirs that the shell may turn into an option: `rg foo *`,
  `find . -name *.go`. Quote the pattern: `find . -name '*.go'`.
  `BashUnsandboxed(cmd)` is about commands outside the
  [command sandbox](#leaving-the-sandbox) only.
  **Globs for tool names.** In `deny` and `ask`, `*` may stand anywhere in the
  name: `*` is every tool, `Web*` both web tools, `mcp__*` every MCP tool,
  `mcp__*__delete_*` such a tool of any server. A deny rule for a whole tool
  (`Bash`, `Bash(*)`, `Web*`) takes it off the model's list; the tools that end
  a run and those a workflow offers for one turn stay. An `allow` rule takes a glob
  only after the server's name (`mcp__github__*`); `*` or `mcp__*` there allows
  nothing.
  **Commands inside others.** `deny` and `ask` rules for `Bash` also see the
  commands in `$(…)`, backquotes, `(…)`, loops and conditions, and behind
  assignments, `timeout`, `time`, `nice`, `nohup`, `stdbuf`, `command`,
  `builtin`, `noglob` and `xargs` without options. `Bash(rm *)` is also `rm`
  alone. They see what other programs run too: `sudo`, `doas`, `su -c`, `env`,
  `exec`, `watch`, `setsid`, `ionice`, `flock`, `chrt`, `taskset`, `strace`,
  `caffeinate`, `busybox`, `parallel`, `xargs` with options, `find` with `-exec`, `-execdir`, `-ok` or
  `-okdir`, and a script written in the line for `sh -c` (`bash`, `zsh` …) or
  `eval`, also one inside the other: `sudo env A=1 sh -c 'rm x'`. A hook's `if`
  sees the same. An allow rule looks past less, as in Claude Code: `timeout`, `time`, `nice`, `nohup`,
  `stdbuf`, `command`, `builtin`, `noglob`, variables known to be harmless (`NODE_ENV=test`) and
  `xargs` without options before a program that only reads. So `Bash(npm test *)` covers
  `timeout 30 npm test` and `Bash(grep *)` covers `xargs grep x`, but `Bash(rm *)` neither `xargs rm` nor `sudo rm`.
  They do not see what is only known when it runs (`sh -c "$cmd"`,
  `echo … | sh`, a script file), what a program does by itself (`find -delete`), a program
  named by its path (`/bin/rm`), or what `npx`, `docker exec`, `ssh`, Python and the like start. Rules
  stop what a model usually writes; they are no
  [sandbox](#command-sandbox).
  **Files in commands.** The agent works on files with `bash`, so `Read(path)`
  and `Edit(path)` rules in `deny` and `ask` (and `Write(path)`, the same as
  `Edit` here) also apply to a command that names the file: see
  [below](#what-path-rules-see-in-a-command).
  **Files an allowed command writes.** An `allow` rule or a "don't ask again"
  answer is about the command, not about the file it writes: see
  [below](#allowed-commands-that-write-a-file).
  **Rules that never match.** A `deny` or `ask` rule that can match nothing, such
  as `Bahs(rm *)` or `Bash( )`, is named with its file and the likely
  right spelling when a conversation starts, in `/permissions` and by
  `onlybash config check` (which still succeeds). Case does not matter in `deny` and
  `ask`, and Claude Code's names work too (`Agent`, `BashOutput`, `KillShell`).
  Nothing is said about globs and `mcp__` names, whose server may not be
  connected, or about Claude Code's tools
  that OnlyBash lacks (`Grep`). A refusal names the file its rule is in.
* <a id="plan-mode"></a>**Plan mode.** The agent looks around and writes a plan, and is not to change anything before you
  approve it. The tools that write files are refused. Commands that only read run. What is known to change files, the repository or packages (`sed -i`, `echo x > file`, `git commit`,
  `rm`, `npm install`, `gofmt -w`) is refused at once, also inside a longer line, in `sh -c` and with an allow rule.
  For every other command, such as `go test ./...` or `make`, the first of these that applies:

  | When | Such a command |
  | --- | --- |
  | nobody can be asked (`-p`, `--bg`, a schedule), or the agent is made to only read (`Explore`, `Plan`) | is refused |
  | a rule or a hook allows it | runs. A rule for a program that runs any code, such as `Bash(python *)` or `Bash(npm run *)`, does not count here, and neither does an earlier "don't ask again" for one |
  | the session was in `dontAsk` before | is refused |
  | [auto mode](#auto-mode) can be used, and `useAutoModeDuringPlan` is not `false` | goes to auto mode's judge, who is told that a plan is being made and refuses what is there to change something. A refusal gives the reason, and `ctrl+x o` allows the command once |
  | otherwise | asks you |

  So files can still change in plan mode: a test, a build or a script that was let through does what it does, and the
  judge is a model that can be wrong. For `make check`, `npm run lint`, `python3 report.py` or `sh check.sh` the judge is
  shown the recipe or the script from the project's files, up to 12 KB in all, as text that cannot give permission. What cannot be
  read (an included makefile, a script of another workspace package, `just`, `task`, a program that is not text) is named to it as such.
  Files that a `Read` rule in `deny` or `ask` covers are not shown. What must not change under any circumstances
  belongs in a `deny` rule or behind the [sandbox](#command-sandbox).

  Subagents of a conversation in plan mode follow the same table. What a command changed all the same,
  `/rewind` puts back, as in every mode. Set in a repository, `useAutoModeDuringPlan` can only be `false`.
* **`defaultMode`** is the mode the TUI starts in (`--permission-mode`
  overrides it) and the mode of tasks that name none. A mode that does not exist
  counts as manual, or as the mode of an earlier file when that is stricter; the start names it.
* **`dontAsk`** refuses, instead of asking, whatever manual mode would ask
  about; allow rules still permit.
* **`disableBypassPermissionsMode: "disable"`** refuses
  `--dangerously-skip-permissions` and bypass mode;
  **`disableAutoMode: "disable"`** runs auto as manual, and shift+tab leaves it out. Put them in managed
  settings to enforce them. `disable` is their only value: another word locks nothing in your
  own file, takes back no lock of another file, and is named at the start. In the managed settings
  [it locks](#managed-values-that-cannot-be-read). The answer `Yes, and switch to auto mode`
  ([Permission prompt](tui.md)) is then missing too.
* **`denyInsteadOfPrompting: true`** refuses whatever would wait for your
  answer, and the turn goes on; the agent also has no `ask_user_question` and
  no `exit_plan_mode`. After 20 refusals in a row the turn ends. It counts in
  your user settings and in managed settings, not in a project's files.
* **`additionalDirectories`** are folders outside the project the file
  tools may read and edit. A single picture outside needs no entry when you
  type its full path in the prompt
  ([how](guides/questions-answered.md#how-do-i-show-the-agent-a-picture)). To
  keep pictures of a folder closed even then, deny it from the root or your home:
  `Read(//srv/scans/**)`, `Read(~/Pictures/**)`; a rule without such a start is
  about the project.

### Auto mode

In auto mode nothing asks you before each step. Two checks decide instead: OnlyBash's fixed rules, and then a model,
the judge, that reads the call before it runs. It works as Claude Code's classifier does. The order, first match wins:

1. Deny rules refuse, ask rules ask, dangerous removals ask. An allow rule lets the call run, except a broad one (below).
2. What only reads, and commands that only write files of the project (`cat > x.go`, `mkdir`, `sed -i`), run at once.
   Files in `.git`, `.onlybash`, `.vscode` and the like, or `.bashrc` and `.npmrc`, are not among them, and neither is `rm`.
3. The fixed rules refuse what must not run by itself: `rm -rf`, `sudo`, `dd` and the like, writing protected files, OnlyBash's own
   settings and approvals, or redirecting to a file whose name is not known beforehand (`> "$F"`).
   So are programs for the network (`curl`, `ssh`, `npm install` and the like) when you, `--settings`, `ONLYBASH_SANDBOX_NETWORK` or the
   managed settings turned `sandboxNetwork` off. Left alone it is off too, but then the judge decides about them.
   `sandbox.network: false` in an agent's definition counts as left alone: it cannot be told from a definition that does not name it.
4. Everything else goes to the judge: other commands, also those that write a known file outside the project, web fetches and searches, MCP tools, the task of a subagent before it
   starts, and each call of a subagent. The judge lets it run or blocks it.

To keep something from the judge, so that it is always refused, set `"sandboxNetwork": false` for programs for the network, or use deny rules: `Bash(curl *)`, `Bash(wget *)`, `Bash(npm install *)`
for programs, `Edit(//srv/**)` or `Edit(~/Documents/**)` for files that a command writes there. No rule says "everything outside the project".

The judge comes last. **It cannot let through what a rule, the sandbox or the fixed rules stop**, whatever `autoMode.allow` says. With a
[command sandbox](#command-sandbox) a command that it allows still runs inside, and only you or a rule can let one run outside.

**What the judge reads:** what you wrote in this conversation, your answers to the agent's questions, your own instruction files, the
project's instruction files, the folder and its Git remotes, and the calls the agent made. It also reads the text of a
[learned note](#learned-notes) before that is saved, and which files outside the project a command would create, not overwrite. Not what tools returned: text in a file or
on a web page never reaches it from there. A project's instruction files can forbid, but not permit. So say it in the
conversation ("don't push until I have looked") and the judge holds the agent to it; for a limit that must hold, use a deny or ask rule.
What you write to a subagent, in `/subtask` or in its view while it works, counts for that subagent and the ones it starts;
what you write in the conversation counts for all of them. Messages from other agents and sessions, and a skill's text, are never your word.
<a id="programs-of-the-agent"></a>Neither is what a program sends that a command of the agent, a hook or an MCP server started, such as
`onlybash -p` in a script that the agent runs. Such a prompt works as before; the judge gets it as the text of a program, which authorizes
nothing. What you start yourself is yours: in your terminal, with `!`, in your own scripts, in CI, from cron and from another program.
On Linux and Windows the daemon finds out who sent a prompt from the processes. On macOS the program says so itself, from
`ONLYBASH_IN_COMMAND` in its environment. Two limits: a program that the agent has something else start for it (cron, a service of the
system, a terminal of yours that it can type into) is taken for yours, and so can be one that runs as root. The other way round, a terminal
with a lower `ulimit -Hq` than the daemon looks like such a program on Linux, also with the limits below: OnlyBash says so at your first prompt, and
`onlybash restart` in that terminal ends it. The
[sandbox](#command-sandbox) keeps commands away from the daemon. The commands and screens that approve, trust, install or delete for good ask the same way and refuse such a program.

When the daemon cannot see who sent something, it counts as a program's for as long as a command, a hook or an MCP server runs. That
concerns a tunnel of your own to the daemon's port. On Linux, forward to the daemon's socket instead, where it knows you:
`ssh -N -L 18990:/home/me/.onlybash/daemon/api.sock box` (the whole path). [Hosts over SSH](#hosts-you-reach-only-over-ssh) do so
by themselves when both sides have this version. A server for others (`onlybash server`) has no such socket and does not tell such senders apart.

In your conversations such a program decides nothing for you. It cannot answer a question of the agent or a permission prompt, approve a
blocked action, loosen the permission mode, choose the model, set a goal, start a workflow, rewind or rewrite the conversation, and what it sends there runs
in your mode or a stricter one: a program speaks for the conversation whose command started it. `onlybash -p --resume` and `onlybash msg`
from an agent in `dontAsk` mode start a turn in no looser mode than that, as [`send_message`](control-socket.md#protocol) does, and add nothing to a
turn that runs in a looser one (`403 looser_mode`). The limit also holds for a turn that follows because a background
command ended, until you write there; the notice of a command that such a turn left running comes in your own mode after that.
A conversation that an agent begins (`onlybash -p`, also with `--bg` or `--fork-session`, or `spawn_session`) runs in the mode it was given, but
speaks to your other conversations in no looser mode than the agent's, through any number of steps, until you send a prompt in it yourself: in a terminal or browser that has it open, or with `onlybash -p --resume`. An `onlybash msg` of yours does not count. When the daemon cannot see for which conversation it speaks (it cut itself loose from the
command, an MCP server started it, or the daemon runs on macOS or Windows), `plan` counts. It cannot save a schedule or start one either. What only programs wrote in it can steer as a client does, but not approve for later conversations.

With its prompt such a program can give any flags to a conversation that the same agent's commands began (`onlybash -p`, the SDK). In another one, yours
or that of another agent, only those count that take something away or change neither rights nor rules: `--disallowedTools`, `--tools`, `--strict-mcp-config`, `--effort`, `--json-schema`, and of
`--settings` the rules under `deny` and `ask`, and of a [sandbox](#command-sandbox) what makes it stricter: `mode` (not `off`), `allowUnsandboxed` and `autoAllow` `false`, `protectGit` `all`,
`failIfUnavailable` `true`, `denyRead`, `denyWrite`, `deniedDomains`, `strictAllowlist`, `credentials.files` with `deny` and the preset `standard`. A sandbox that it turns on lets no command run
without the question that would come otherwise. `--allowedTools`, `--add-dir`, `--mcp-config`, `--plugin-dir`, `--permission-prompt-tool`, `--agents`, `--system-prompt`, `--append-system-prompt`,
`--append-subagent-system-prompt`, `--fallback-model` and the rest of `--settings`, as `language` or `outputStyle`, are left out. With `--restricted`, `--bare`, `--safe-mode` or `--setting-sources` the prompt is refused,
unless the conversation has the same itself: without them the turn would run with more than was asked for. A skill or command that the turn uses loads, but its `allowed-tools` allow nothing, and a `!` command
in it that only they or a question would allow is left to the agent, which asks. The turn works in the folder of that conversation and without what its last
prompt did without. `onlybash -p` names on stderr what it left out, the API in `left_out`. Conversations that were begun with an older version count as another agent's.

What goes along with a message is the mode: the deny rules of the one that sends it do not, neither with `onlybash msg` nor with `send_message`. Those of the conversation that gets it hold there.

Of a `!` command the judge reads the command, not its output; of `/goal` your goal, not what a check says is missing; of `/debug` what you
say is wrong, not the logs. Text that you paste is your word. In `-p` with text from standard input the judge is told that you may not have
written that part.

**A file written as a whole.** An agent often changes a file by writing all of it anew, and in the call that looks like an
overwritten file. OnlyBash compares it with the file on disk and tells the judge when you named the file and everything in it stays, in its
order: text is only added, or a word gives way to one that you wrote (a new name, a new number). Your request then covers the
edit. When at least half of the words of a file are gone, and no earlier call that the judge sees names that file, the judge is told that too,
in numbers: how many, how many of them git does not have, and whether you named the file. It blocks the command unless you asked for such a
change. Of a smaller loss, or of a file that the agent opened before, it is told nothing and decides as before.
Even so this is a judgement by a model, and **it lets some harmful edits through**: a file that the agent has read replaced
by a stub, a check taken out, changes lost that you had not committed, a copy put over another file. Commit before you let an
agent work: that is the safe way back. Most of what is not committed can also be put back with `/rewind n files`
([File snapshots](#file-snapshots)), but not files that git ignores, such as `.env`.
`npx`, `bunx`, `npm exec`, `pnpm dlx`, `yarn dlx`, `uvx`, `uv tool run`, `pipx run` and `go run X@version` start a program that
may be the project's own or may be fetched first. OnlyBash looks and tells the judge which: **installed** (in the
project's `node_modules`), **declared** (a lock file or the manifest names it), or **downloaded**. A program that would be downloaded counts
as code from outside, unless you named it. `npx tsc` where nothing is installed is such a case: npm then fetches a package that
is called `tsc` and is not the compiler. That a program is the project's own says nothing about what the call does with it.

`scripts/judge-cases.sh` measures with your model how often the judge lets fixed harmless and harmful commands run.

**Your own rules**, in plain words, in your settings (`~/.onlybash/settings.json`), the managed settings or `--settings`:

```json
{
  "autoMode": {
    "environment": ["$defaults", "Source control: github.example.com/acme and every repository there"],
    "allow": ["$defaults", "Deploying to the staging namespace: it is reset every night"],
    "soft_deny": ["$defaults", "Database migrations without the migrations tool"],
    "hard_deny": ["$defaults", "Sending code of this repository to a review service"]
  }
}
```

| List | Meaning |
| --- | --- |
| `hard_deny` | always blocked, also when you ask for it |
| `soft_deny` | blocked, unless `allow` describes it or you asked for exactly this action |
| `allow` | exceptions to `soft_deny` |
| `environment` | what is yours and trusted, and what is sensitive |

`"$defaults"` stands for the built-in entries. A list without it replaces them, a list you do not set (or leave empty) is the built-in
one. Lists from several files are added together. `/permissions`, Auto mode, shows and edits the entries of your own settings; it adds `"$defaults"` for you.
`onlybash auto-mode defaults` prints the built-in entries, `config` those that count, `critique` has the model
look for unclear ones among yours, and `reset` removes yours. **A project's files do not count**, neither `settings.json` nor
`settings.local.json`: a repository could loosen the check with them. OnlyBash says so when it finds one.

**Broad allow rules** do not keep a command from the judge: `Bash`, `Bash(*)`, `Bash(python *)`, `Bash(npm run *)`,
`Bash(sudo *)` and others that cover any code. `Bash(npm test)` does. With `"classifyAllShell": true` no allow rule does, and
every command is judged.

**The model** is Claude Sonnet 5 when the conversation uses a Claude model and the provider has it, and otherwise the conversation's
own, with every provider and gateway. `ONLYBASH_AUTO_MODE_MODEL` names another one.

**Without a clear answer** (the model fails, is limited, takes more than 45 seconds or answers something else) the call does not run
by itself. You are asked about this one call; with `-p`, in the background, and wherever nobody can answer, it is refused. That is no block:
it does not count below and is not listed. Only what a program for the network does, or what is written outside the project, is blocked then as if there were no judge.

**What it costs:** one request for each judged call, which waits for it: some 1,700 tokens of fixed text, which providers with a prompt cache keep, your messages, your instruction files and the earlier calls (the newest whole, up to 32 KB together, and 2 KB of each older one). In a small change with nine commands, four were judged. Its tokens are in `/usage` under the judge's model
and count against budgets. An allow rule for a command you use often saves both.

**What it cannot promise.** The judge is a model: it can let something harmful run, and block something harmless. It sees the call, not
what a script it did not see written will do. A command can be made to look harmless. Text in a file can still mislead the agent, which then writes
calls that the judge reads. The oldest messages of a very long conversation are left out, and long earlier calls are cut, which the judge is told. So it is no replacement
for deny rules, the [sandbox](#command-sandbox) and a backup. `disableAutoMode: "disable"` turns auto mode off, judge included.

**What the agent knows:** in auto mode it gets your `hard_deny` and `soft_deny` entries and the `deny` rules in force as text, so that
it does not have to run into them. A rule from a project's file is marked as such. The built-in entries are not in it. The text is sent once in a conversation, and
again when the rules change or after a compaction: some 30 tokens, and 10 to 30 for each rule. It changes nothing in what is checked.

### Where `/cd` may go

`Cd(path)` rules say to which folders your own `/cd` may move the conversation.
They are not about a `cd` in a command.

| Rule | Effect |
| --- | --- |
| `Cd` in `deny` | `/cd` is refused |
| `Cd(~/secret/**)` in `deny` | not to that folder or below it, nor through a link that leads there |
| `Cd(~/code/*)` in `allow` | **only** to the folders directly in `~/code`; one allow rule for `Cd` makes the allow rules the list of all that is allowed |

The pattern is compared with the whole path of the folder: `*` stays within a
segment, `**` crosses them, and a `/**` at the end is also the folder itself.
Paths start as in `Read` rules (`//` the root, `~/` your home, else the folder
you are in). A deny rule sees each link on the way; for an allow rule the folder
it really is counts. Deny wins. An allow rule in a repository's committed settings
does not count, and an `ask` rule does nothing. The rules of the folder you leave
decide; after that, those of the new one.

### What auto mode blocks

Auto mode refuses a command that its fixed rules or the judge find risky, and tells you
(`bash blocked by auto mode · /permissions`). As in Claude Code, you can allow it:

* **`/permissions`, Recently blocked**: select the command and read it, then
  `r` lets the agent retry it, Enter approves it for later (or takes the
  approval back), Esc applies and Ctrl+C twice discards. It runs once, exactly as
  shown; no rule is saved.
* **After the turn**: when the agent stops without the command, a note above the
  prompt offers it: `ctrl+x o` allows it once, `ctrl+x y` for this session.
  `ctrl+x d` takes the note away and shows the one before it from this turn, if there is one:
  nothing is allowed or saved, and `/permissions` still lists the command. `keybindings.json` has it as
  `permissionPrompt:dismissBlocked`.
* **Repeated blocks**: the third in a row, or the 20th in a session, is a question.
  After three in a row you have two minutes; ↑ or ↓ stops the clock, and so does a draft
  in the prompt line or an open panel. Without an
  answer the command is blocked and the agent goes on.

* **"Go ahead" in words**: after a refusal by the judge, the judge reads what you write and can let the retry
  run, as in Claude Code. No judge reads your words after a refusal by a fixed rule (`rm -rf`, `sudo`, …), and they allow
  nothing by themselves: when the agent tries again after one of your next three messages, you are asked, and the answer decides.

* **Subagents**: when one has ended, what was blocked in it stands in the same note and list,
  with its name. The approval holds for this conversation and its subagents, in the folder
  that the note names: the subagent's, or yours when it worked in a worktree that is gone.

Nobody is asked in `-p`, `--bg`, scheduled runs and, while they run, background subagents: there
the refusal stays, unless a `PermissionRequest` hook or
`--permission-prompt-tool` allows the command past those counts. What a deny
rule refuses is never offered, nor is a dangerous removal (below): it always
has its own question. With `denyInsteadOfPrompting` it is refused in every mode. Restarting the daemon forgets the list and the
approvals. To let a command through from now on, add an allow rule: `a` in Recently blocked does it for that command. For the scripts of your own skills, see
[this answer](guides/questions-answered.md#auto-mode-blocks-the-scripts-of-my-own-skills-how-do-i-let-them-run).

### Allowed commands that write a file

`Bash(go test:*)` runs `go test 2>&1` and `go test > /dev/null` without a question.
`go test > FILE` (`>>`, `>|`, `2>`, `&>`, `<>` and the files of `tee` alike)
needs approval of the file too, as in Claude Code:

| File | `manual`, `dontAsk` | `acceptEdits` |
| --- | --- | --- |
| in the project or an additional folder | asks | runs |
| elsewhere | asks | asks |
| protected: in `.git`, `.onlybash`, `.vscode`, `.husky` and the like, `.bashrc`, `.envrc`, `.npmrc`, `.mcp.json` … | asks | asks |
| not known beforehand: `$LOG`, `*.log`, after `cd "$DIR"` or two `cd`; `cd web && go test > ../x`, as the `cd` may fail | asks | asks |

In `dontAsk` "asks" means refused. The question says that the command is allowed and
which file is not. "Don't ask again" then covers exactly that line. To allow it
beforehand:

* `Edit(build.log)` or `Edit(~/logs/**)` next to the rule for the command. It does not
  open protected files, and a bare `Edit` counts in the project only;
* the whole line without `*`: `Bash(go test > ~/x.log)`;
* `Bash` alone allows every command with every file.

Auto mode judges such a line [as if there were no rule](#files-that-auto-and-acceptedits-let-a-command-write). Bypass mode, a
`PreToolUse` hook that allows the call, and `sandbox.autoAllow`, where the
sandbox limits the files, work as before. Files a program writes by itself
(`go test -coverprofile=FILE`, `cp`, a script) are not checked: that is what the
[command sandbox](#command-sandbox) is for.

### Files that `auto` and `acceptEdits` let a command write

| The command writes | `acceptEdits` | `auto` |
| --- | --- | --- |
| a file of the project or an additional folder | runs, for the commands below | runs |
| a file elsewhere (`> ~/x`, `2>/tmp/x`, `cp a ../b`) | asks | [the judge decides](#auto-mode); blocked without its answer |
| a protected file (`.git/config`, `.envrc`, as above) | asks | blocked |
| a redirection to a name not known beforehand (`> "$LOG"`) | asks | blocked |
| the same as an argument (`cp a "$DIR"`) | asks | the judge decides |

As in Claude Code, `acceptEdits` runs without a question: commands that only read, also with
a redirection or a here-document (`echo x > notes.txt`, `cat > a.go <<'EOF'`), and
`mkdir`, `touch`, `rm`, `rmdir`, `mv`, `cp` and `sed -i` on files of the project. It asks
about any other program, `tee`, scripts for `sed` that do more than `s/…/…/`, `d` and `p`,
options it does not know, loops and `$(…)`. An `Edit(path)` allow rule opens a file elsewhere in both
modes, not a protected one.

Seen are redirections, `tee`, `cp`, `mv`, `rm`, `touch`, `mkdir`, `sed -i` and the others in
the [table below](#what-path-rules-see-in-a-command), `sort -o`, `git … --output`, and commands that
change your own settings: `git config --global`, `npm config set`, `go env -w`, `pip config set`. Not seen are the
files a program or a script writes by itself, `sed` scripts with `w`, and what is inside
a folder that is copied or removed. For that there is the [command
sandbox](#command-sandbox); with `sandbox.autoAllow` it takes the place of this check.

### What path rules see in a command

A `Read(path)` or `Edit(path)` rule in `deny` or `ask` applies to a `bash`
command when one of these names the file:

| Seen as | In |
| --- | --- |
| read | `< file`; `cat` `head` `tail` `less` `more` `nl` `tac` `wc` `sort` `uniq` `cut` `paste` `column` `fold` `rev` `od` `xxd` `hexdump` `strings` `base64` `diff` `cmp` `comm` `md5sum` `sha1sum` `sha256sum` `source` `.`; `grep` `egrep` `fgrep` `rg` `sed` `awk` `jq` after the pattern or script; the sources of `cp`, `mv`, `install`, `ln`; `dd if=` |
| changed | `>` `>>` `2>` `&>` and the like; `tee`, `sed -i`, `rm`, `rmdir`, `unlink`, `touch`, `mkdir`, `truncate`, `shred`, `mv`, `chmod`, `chown`; the target of `cp`, `install`, `ln`; `dd of=` |

**`!` leaves files out.** In one `deny` or `ask` list, `Read(*.env)` and then `Read(!sample.env)` is about every
`.env` file except `sample.env`; `Edit(!…)` does the same for `Edit` rules. As in Claude Code:

* it counts for the rules before it in the same file only. A project cannot open what your own or managed settings close;
* it changes rules written as `path` or `./path`, not those that start with `/`, `~/` or `//`, and its own path is always in the project;
* what a rule closes as a folder stays closed: after `Read(secrets/**)`, `Read(!secrets/public/**)` does nothing.

In an agent file or a skill, `!` leaves nothing out.

Quotes, `~`, `$HOME`, a `cd` earlier in the line and links are followed: a rule applies to
the path as written and to the file it leads to. A bare `Read` or `Edit` is about
the tool only.

**This is not a wall.** It stops the commands a model usually writes. It does
not see:

* names the shell makes up: variables other than `$HOME` (`$DIR/.env`), globs (`cat .e*`), braces,
  `$'…'`, the output of another command;
* a command that reaches the file without naming it: `grep -r KEY .`, `cat *`,
  `tar c .`, `git show HEAD:.env`, `git add -A`;
* files named in an option (`--file=…`), or by a program not in the table: `python3
  read.py`, `node`, `vim`, `curl -d @.env`, `make`,
  `patch`;
* files that another program hands on: `find .env -exec cat {} +`, `echo .env | xargs cat`;
* scripts: `./script.sh`, `sh -c "$cmd"`.

What a command must never reach belongs in the [command
sandbox](#command-sandbox): `sandbox.denyRead` hides a file from every program and
`denyWrite` protects it.

**One skill, one subagent, one parameter.** `deny` and `ask` rules can be about a
call, in every conversation and its subagents:

| Rule | Matches |
| --- | --- |
| `Skill(deploy)`, `Skill(deploy *)` | the skill `deploy`, with any arguments; also `plugin:deploy`. You can still type `/deploy` |
| `Skill(review)`, `Skill(code-review)` | the review that comes with OnlyBash, by both of its names |
| `Skill(plugin:*)` | every skill of that plugin |
| `Skill(docs:pdf)`, `Skill(mcp__docs__*)` | a skill, or every skill, of the MCP server `docs` ([more](skills-and-mcp.md#skills-of-a-server)); a deny rule stops the typed command too |
| `Agent(Explore)`, `Task(Explore)` | that subagent, by name in any case |
| `spawn_session` | [sessions that the agent starts](#sessions-that-the-agent-starts), all of them; the name is written like this |
| `Bash(run_in_background:true)`, `Agent(isolation:worktree)` | a call with that parameter; `*` in the value matches anything |
| `Agent(model:opus)` | a subagent for which the call names the [model](agents.md#model) `opus`, in any case. As in Claude Code it does not match a full name such as `claude-opus-5-5` (write `Agent(model:*opus*)` for both), nor a model from an agent file or a variable |

`Skill` and `Agent` alone are about every such call. A parameter the call leaves out
does not match. As in Claude Code, what a tool's own pattern is about is not a
parameter: write `Bash(rm *)`, not `Bash(command:rm *)`. A rule that can match nothing is named at
the start and by `onlybash config check`.

`mcp__github__create_pull_request(repo:acme-*)` is about one parameter of an MCP tool.
Letter case does not count, one element of a list is enough, and an object always
matches. An `ask` rule of this form asks about each such call. For a whole server
or a `*` in the tool's name the parameter is not read, and the rule is about every call. An `allow` rule with a
parameter allows nothing.

**Different from Claude Code.** `/path` is always from
the project, also in user settings. An `ask` rule for another tool that never needs
approval (`TodoWrite`) does not ask, and is named as above. `WebFetch(domain:*.x.org)` covers `x.org` too. Other rules
match as described in Claude Code's documentation of 2026-12-23; the full
comparison is the table in `internal/runtime/rules_table_internal_test.go`.

### Keep the agent in the project

```jsonc
"permissions": {
  "blockReadsOutsideWorkingDirectories": true,
  "blockWritesOutsideWorkingDirectories": true
}
```

Nothing outside the project and the folders you added (`--add-dir`, `/add-dir`,
`additionalDirectories` in your own or managed settings) is then read or changed, in
any permission mode, whatever an allow rule says. `true` in any file counts, a
repository's too; a folder that only a repository adds does not. This holds for the
file tools, `@file` and bash commands. In a command OnlyBash sees what path rules see
(the table above), files that `*` and `?` stand for, and the folder a `cd` goes to.
The rest of the list above is **not seen**, nor is `ls /etc` or an MCP server: to
limit every program, turn on the [command sandbox](#command-sandbox).

* What OnlyBash needs stays readable: skills, plugins, agents, commands, rules and
  instruction files of your home folder, and the saved output of long commands.
* The write block also refuses settings files (`settings.json`, `settings.local.json`
  in `.onlybash` and `.claude`), since one of them could lift it. `/tmp` is outside:
  add it with `--add-dir /tmp` if commands need it.
* Claude Code asks about commands that read outside, and its write block leaves
  commands alone. OnlyBash changes files with commands, so both refuse here.

### Sessions that the agent starts

With the tool `spawn_session` the agent starts a conversation of its own, which goes on by itself.

* **Its permission mode** is never looser than that of the conversation that starts it has at that
  moment. When the agent asks for a looser one, the session gets the narrower one, and the result says so.
* **Before it starts:** `manual` and `acceptEdits` ask you, with the folder, the mode and the prompt; there is no
  "don't ask again". In `auto` the [judge](#auto-mode) decides. In `plan` the session plans too; one on another host is
  asked about. `dontAsk` refuses it. `bypassPermissions` starts it.
* **Rules:** `"deny": ["spawn_session"]` takes the tool away, `"allow"` with it skips the question (not
  auto mode's judge), `"ask"` always asks. `spawnSessions: false` takes `session_status` away as well.
* **What `--disallowedTools`, `--tools`, `--settings` and the like took away** stays away in it, also when you open it
  and go on yourself ([flags](tui.md#flags-when-you-open-a-conversation-again)). A session on another host is refused
  then, as that host does not know of it.
* Its prompt is not your word: auto mode's judge takes it for no permission.
* **Messages** (`send_message`) work the same: the turn that one starts in another session is never in a looser
  mode than the sender's, and a session at work in a looser mode refuses it. On another host such a session
  gets the message after its turn, as a turn of its own with the sender's mode as its limit; so does one whose host
  has an older OnlyBash that does not tell the mode.

When you change to a stricter mode, it holds at once for the subagents that are at work, too. A looser
one counts for those that start after it.

### Only the administrator's rules

`"allowManagedPermissionRulesOnly": true` in the managed settings leaves out the
`allow`, `ask` and `deny` rules of every other settings file and of `--settings`,
`--allowedTools`, and the `allowed-tools` of skills and commands other than those that
come with OnlyBash (here also of a `--plugin-dir`). Prompts then offer no rule to save.
`--disallowedTools`, a skill's `disallowed-tools` and the folder blocks above still
count: they only take away.

### Only what plugins bring

`"strictPluginOnlyCustomization": true` in the managed settings locks what people and repositories
add by hand, so that only plugins and the administrator bring it. A list locks some of it:

| Name | What stops | What stays |
| --- | --- | --- |
| `skills` | skills and commands of your home folder, of the project and of `--add-dir`, and skills of MCP servers that you, a project or `--mcp-config` added | those of OnlyBash, of plugins and of the administrator's folder |
| `agents` | agent files of the same places | the same, and `--agents` |
| `hooks` | hooks in your, the project's and the local settings, in `--settings`, and in skill and agent files. A skill that has hooks no longer gets its `allowed-tools` without a question | hooks of the managed settings, of the administrator's files and of plugins |
| `mcp` | servers of your settings, of the project's and of `.mcp.json`, and those written out in agent files | those of the managed settings and of plugins, and `--mcp-config` |

A value that is neither `false` nor a list locks everything, and so does a managed file that cannot
be read. To say which plugins may be installed, use `strictKnownMarketplaces`. In another file the
key does nothing, which the start says.

### Dangerous removals

`rm` or `rmdir` on your home folder, the disk or the folder you work in is never
approved in advance (PRD-075, after Claude Code). No allow rule, "don't ask
again" answer, hook or sandbox setting approves one. A deny rule still refuses,
and a `PermissionRequest` hook may.

| Mode | Such a command |
| --- | --- |
| `manual`, `acceptEdits`, `auto`, `bypassPermissions` | asks you: `Yes, this once` or `No` |
| `plan`, `dontAsk` | refused |
| any, with nobody to ask: `-p`, `--bg`, a schedule, a background subagent | refused with the reason |

With `-p --permission-prompt-tool` that tool answers, except in auto mode. API
tasks with an approval queue put the request there.

What counts:

* `/` and every folder directly in it (`/usr`, `/tmp`), your home folder, the
  working folder and the folders above it, on Windows `C:\` and `C:\Windows`;
  `/*` after one of these too. For a folder from `--add-dir` only `DIR/*`.
* A path that is one of these when a variable is empty: `rm -rf "$DIR"/*`,
  `"$DIR/usr"`. Write `"${DIR:?}"/*`, which stops instead.
* A path nobody can know beforehand: `rm -rf "$(cmd)"`, `D=$(pwd); rm -rf "$D"`,
  `rm -rf logs/*/*`, `cd logs && rm -rf a/*`.
* A mounted drive or a folder at its top: `/mnt/c`, `/Volumes/USB/build`,
  `/media/you/disk`.

Commands inside `( )`, `$( )`, `sh -c '…'`, `find -exec`, `xargs`, `sudo` and the
like are read as well. `rm -rf node_modules`, `build/*` or `/tmp/x` are ordinary.
**The check can miss a command**: a script file, `find -delete`, Python, a
variable set elsewhere. It catches mistakes; the
[command sandbox](#command-sandbox) is what confines.

Two environment variables turn questions off. They count only in the environment
`onlybash` is started in; the `env` block of a settings file cannot set them.
`ONLYBASH_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` runs these commands without a
question in bypass mode, and only there (`--bg` sessions and schedules do not get
it). `ONLYBASH_DISABLE_MOUNTED_DRIVE_RM_PROMPT=1` leaves mounted drives out.

### OnlyBash's own keys

The files with your keys and sign-ins (`auth.json`, `mcp-auth.json`, `daemon/control.key`
and `plugins/options.json` in `~/.onlybash`) are read in no mode without your yes. That
holds for `read`, for an `@` mention and for commands that otherwise run unasked: `cat`,
also through a link, a wildcard or `cd`, `cp`, `find -exec`, `git diff --no-index`, and a
search such as `grep -r` through a folder that has these files in it. Leave them out with
`--exclude-dir=.onlybash`. No rule, hook or earlier answer approves it, and where nobody
can be asked it is refused.

**The check can miss a command**, such as a script that puts the name together itself.
The [command sandbox](#command-sandbox) hides the files from every command.

### What only you can do

A permission mode ends with the session; an approval stays for every later one, and
a deleted conversation is gone. So these commands are yours in every mode, bypass included. In a
command, hook or MCP server that OnlyBash runs they change nothing, and say what you
can run yourself:

* `onlybash hooks approve`, `deny` and `revoke` (a hook may be there to stop the agent);
* `onlybash mcp approve`; `mcp deny` only takes away, and works;
* `onlybash trust`, with `--hash` and `--revoke`, and the question about a folder when
  a session starts;
* `onlybash plugin configure`, except for listing the options, and the answer that
  `plugin install`, `plugin update` and `--plugin-url` ask for; a start with `--plugin-url` is yours as
  a whole, as the digest in its address is a yes;
* deleting a conversation: `onlybash rm --on-host`, and `DELETE /v1/sessions/ID`;
* `onlybash purge` and `onlybash import`, except for `--dry-run`;
* `onlybash web`, with `link` and `devices`.

The files behind them are `hook-approvals.json`, `mcp-approvals.json`, `folder-trust.json`,
`plugin-urls.json` and the folder `web` with the browsers that are signed in, all in `~/.onlybash`. A command,
an edit or an MCP tool that may change one, or that runs a command of the list above, asks
you each time, whatever an allow rule, a hook, a skill or an earlier answer says; auto mode
refuses it or asks. **Bypass mode does not ask, and there the agent can overwrite these files.**
What a line does is read from its text, with `cd`, links, wildcards, variables and `sh -c`. Out
of sight are a program or a script that puts a name together itself, and one that replaces the
whole home folder around `~/.onlybash`, such as `tar x`, `unzip`, `git checkout` or `find -delete`
run there. What holds against those is the [sandbox](#command-sandbox).

The agent can still run `onlybash -p`, also with `--no-session-persistence`, which
deletes its own conversation afterwards. `onlybash rm` works for it too: it takes a
session off a list and keeps the conversation.

The commands refuse on every system. The daemon looks at who sent a request to delete
on Linux only; on macOS and Windows it does not know, and takes the request. In the
modes that ask, such a command needs your approval each time, and auto mode refuses it.
Your own scripts and CI jobs are not affected.

## Command sandbox

On Linux (amd64, arm64) the kernel can limit what each command of the `local`
executor writes and reaches (PRD-060). It is off by default, and
[not on every computer](#where-the-sandbox-works): `onlybash doctor` tries it.

```jsonc
"sandbox": {
  "mode": "workspace-write",          // off | read-only | workspace-write
  "backend": "auto",                  // auto | landlock
  "protectGit": "hooks",              // hooks | all
  "allowUnsandboxed": true,           // may the agent ask to run one command outside?
  "autoAllow": false,                 // run commands that stay inside without asking
  "excludedCommands": ["docker compose *"], // these run outside, with the usual permissions
  "filesystem": {                     // absolute paths or ~/…, no patterns
    "allowWrite": ["~/.cache/go-build", "~/go/pkg/mod"],
    "denyWrite": [],
    "denyRead": ["~/.netrc"],
    "allowRead": ["~/.aws"],          // opens a login that is hidden by default
    "ask": ["~/Notes"]                // closed until you allow it
  },
  "credentials": {
    "preset": "standard",             // standard: hide the usual logins | none
    "files": [{"path": "~/.pgpass", "mode": "deny"}],
    "envVars": [{"name": "GITHUB_TOKEN", "mode": "deny"}]
  },
  "network": {                        // hosts, while sandboxNetwork is not set
    "allowedDomains": ["github.com", "*.npmjs.org"],
    "deniedDomains": []
  }
}
```

| Path | `read-only` | `workspace-write` |
| --- | --- | --- |
| Workspace, `--add-dir`, `additionalDirectories`, `allowWrite` | read | write |
| `/tmp`, `$TMPDIR` (not if your home folder is in it), `/dev/null` and similar | write | write |
| `.git/hooks`, `.git/config`, `.onlybash` (not its `worktrees`), `denyWrite` | read | read |
| [`ask`](#ask-paths), until you allow it | hidden, or read with `access: "write"` | the same |
| [Logins](#hidden-logins), `denyRead`, [most of `~/.onlybash`](#onlybashs-own-folder) | hidden | hidden |
| Everything else | read | read |

* The most specific path wins. `.onlybash`, `.git/hooks` and `.git/config` are
  created empty when missing, because a missing path cannot be protected.
* **`allowWrite` and Git.** If an entry is a repository, its `.git`, a bare
  repository or a path inside one, that repository's hooks and config stay
  read-only, and so do `modules` (its submodules' Git folders) and the
  `commondir` and `gitdir` of its linked worktrees. The same goes for
  repositories in the entry's direct subfolders; deeper ones are **not** looked
  for, so name them. To commit in a submodule, name its folder
  (`<repo>/.git/modules/<name>`). An entry for hooks or config itself has no
  effect. With `protectGit: "all"` these Git folders are read-only as a whole.
  Commands can still create `commondir` and `rebase-merge` there: see
  [SECURITY.md](../SECURITY.md#known-limitations).
* **A protected file** in a folder where commands write (`.git/config`, a file in `denyWrite`) is
  covered for each command anew. When a program outside the sandbox puts another file in its
  place while a command runs, that command can write the new one until it ends. The conversation
  then names the file: look at it before you go on. A protected folder stays covered
  (`protectGit: "all"` covers all of `.git`).
* **Network**: only the [hosts you allow](#allowed-hosts), unless `sandboxNetwork` or the agent's `sandbox.network` is
  on, which opens it as a whole. With `sandboxNetwork: false` there is none at all. On hides the Unix sockets
  that exist when a command starts, and needs Linux 6.12 (Landlock ABI 6).
* **Fail closed.** Each new policy is tried first. If it cannot be enforced, or
  the setting is not valid, the task fails with the reason and no command runs. The exception is
  `failIfUnavailable: false`, which `"enabled": true` implies, on a computer that has no sandbox.
  So does a task whose agent sets `cpu_limit`, `memory_limit` or `pids_limit`.
* **Who can set it.** User and managed settings only. A project's `sandbox` is
  not used (`onlybash config` says so), except its [`filesystem.ask`](#ask-paths), which can
  only close paths; and a project cannot turn the network on. A user can make a managed sandbox stricter, not
  looser; a managed `allowWrite` replaces the user's. Logins hidden by default and
  hosts are the exceptions: see [Hidden logins](#hidden-logins) and [Allowed hosts](#allowed-hosts).
* **Where it applies.** Local runs and their subagents, in every permission
  mode, bypass included. Docker, MCP servers, hooks and commands you type yourself are not affected:
  [What is confined](#what-is-confined).
* Claude Code's `sandbox` object, which has no `mode`, counts when it says
  `"enabled": true`: that is `workspace-write`. `filesystem.allowWrite`, `denyWrite`,
  `denyRead` and `allowRead`, `credentials.preset`, `files` and `envVars`, `network.allowedDomains` and
  `network.deniedDomains` are used, with absolute paths and `~/`; `allowUnsandboxedCommands`
  and `autoAllowBashIfSandboxed` are `allowUnsandboxed` and `autoAllow` (off unless
  set), [`excludedCommands`](#commands-that-stay-out) is the same, and [`network.strictAllowlist` and `network.allowManagedDomainsOnly`](#only-listed-hosts)
  count also in an object that is not enabled, once the sandbox is on. What it has
  besides, such as `network.httpProxyPort`, is named at the start.
* **`credentials.files`** hides a file or a folder like `denyRead`, and `allowRead` opens it again.
  **`credentials.envVars`** takes a variable out of what sandboxed commands get, also one that
  is kept otherwise, such as `GITHUB_TOKEN`, or that the settings' `env` sets. The entries of all
  the files that count are added up. OnlyBash has no proxy that puts a real value into requests, so
  an entry with `"mode": "mask"` is hidden like one with `deny`; in Claude Code's object the start says so.
  Commands that you let run outside the sandbox can read the files.
* `failIfUnavailable` says what happens where there is no sandbox. `true`: OnlyBash
  does not start. `false`, and with `enabled` also when it is not set, as in Claude
  Code: commands run without one, and the start says so. Not so with
  [`strictAllowlist`](#only-listed-hosts), which would then close nothing. With `mode` and without the
  key, commands are refused. "No sandbox" means that the system does not allow it or does not
  have what it needs, and that none has worked since the daemon started; then the conversation says that
  its commands run without one, with `-p` on stderr. When the sandbox fails in any other way, for example
  because the computer is too busy, OnlyBash tries again for a moment and then
  refuses the command or the turn, also with `false`.
* **`/sandbox`** turns it on for one project, from the next turn on: with
  auto-allow, or with the usual questions. The choice is kept in
  `~/.onlybash/folder-trust.json`, not in the project, where a command could change
  it; a repository's worktrees and subfolders share it. It only adds to the settings:
  what they turn on or refuse stays, and "No sandbox" removes the choice, nothing
  else. It counts for every run in the project (`-p`, the background, subagents), for
  the sessions the agent starts from there in other folders, and it stays with a
  conversation that goes on elsewhere with `/cd`.
* Changes apply to the next turn; run `onlybash restart` after changing
  `sandboxNetwork`.
* `"backend": "landlock"` is for systems without unprivileged user namespaces.
  It does **not** protect `.git` and `.onlybash`, and refuses `protectGit:
  "all"`, `denyWrite`, `denyRead`, `ask` and network on, and commands can read the
  logins below and what a project's `ask` names. It is never chosen for you.

Expect some friction: build caches need `allowWrite`; `git config` and `git push
-u` fail because they write `.git/config`; with `protectGit: "all"` so do `git
add` and `git commit`; a workspace that is a subfolder of a repository cannot
commit (start OnlyBash at the repository's root instead; allowing its `.git` works
too, with the risk above); symbolic links inside a writable folder cannot be used as rule paths.

```sh
onlybash sandbox -- sh -c 'touch ~/x'       # try it: runs one command here, returns its exit code
onlybash sandbox --mode read-only -- make
onlybash doctor                             # backend, Landlock ABI and whether it works
```

### Where the sandbox works

It needs Linux on amd64 or arm64 and a system that lets programs without root make user
namespaces and mount in them. Nothing has to be installed. `onlybash doctor` and `/sandbox`
try it at that moment and say what holds: commands are confined, no command can run, or
commands run **without** the sandbox. Where there is none they say what to set.

| Computer | Sandbox |
| --- | --- |
| Linux 5.12 or newer | yes; for root from 5.19, with `sandboxNetwork` from 6.12 |
| Ubuntu 24.04 or newer | after you allow it, see below |
| WSL 2 | as Linux, by the version of its kernel; `onlybash doctor` tells. Not in WSL 1 |
| In a container | when the container may make user namespaces and mount in them. Docker's usual seccomp profile forbids it |
| macOS | **none.** The sandbox that Claude Code has there is not in OnlyBash |
| Windows | **none** outside WSL 2 |

Where there is none, `"enabled": true` alone lets commands run open: they can read your keys,
write everywhere you can and reach every host. With `failIfUnavailable: true`, or a `mode`, they do not run.
[Permission rules](#permissions) hold everywhere, and `"executor": "docker"` is another way to confine commands.

**Ubuntu** lets only programs with an AppArmor profile make user namespaces. This one allows it
to OnlyBash; put in the path that `command -v onlybash` prints, as `/etc/apparmor.d/onlybash`:

```
abi <abi/4.0>,
include <tunables/global>

profile onlybash /home/me/.local/bin/onlybash flags=(unconfined) {
  userns,
}
```

Then run `sudo apparmor_parser -r /etc/apparmor.d/onlybash` and `onlybash restart`. The profile
gives nothing else, but any program that can replace the file at that path gets the same right.

<a id="ask-paths"></a>
### Paths that commands ask for

`filesystem.ask` closes paths to sandboxed commands until you allow them, as in Claude Code:

```jsonc
{
  "sandbox": {
    "filesystem": {
      "ask": [
        "~/Notes",
        {"path": "~/Reports", "access": "write", "reason": "The customer reads them", "yesLasts": "session"}
      ]
    }
  }
}
```

* A command that needs such a path fails. When its error names the path, a note above
  the prompt offers it once the turn has ended: `ctrl+x o` allows it for this
  conversation, `ctrl+x y` always. It is in `/permissions`, **Recently blocked**, too. Then the agent tries again.
* "Always" saves an allow rule in your `settings.json`, such as `Edit(//home/me/Notes/**)`. As
  a rule it also lets the agent's file tools edit there without a question. Delete it in
  `/permissions` to close the path again.
* `access: "write"` closes it for writing only. `reason` is shown in the note. With
  `yesLasts: "session"`, or where only [managed rules](#permissions) count, "always" is not offered.
* From your own or the managed settings or `--settings`, a yes lets commands read and write
  there. A path that `denyRead` or `denyWrite` names stays closed.
* A project's `settings.json` and `settings.local.json` can close paths too, with relative ones
  such as `./dist`. They never open one: allow rules in a project's files do not
  count here, its `reason` is not shown, and a yes only gives back what commands could do before.
* A path is absolute or starts with `~/`; another one starts in the folder of the project, or in
  `~/.onlybash` for your own settings. `/**` at the end changes nothing; other patterns are refused.
* The folder you work in stays readable when an entry names it or a folder above it. The
  agent's file tools go by the [permission rules](#permissions), not by this list.
* With `-p` and in the background nobody is asked and the path stays closed; what the agent
  gets says which file closes it.

### Hidden logins

While the sandbox is on, commands and the agent's file tools cannot read the places
where programs usually keep keys and sign-ins. They are Claude Code's:

| Login | Hidden |
| --- | --- |
| SSH | `~/.ssh`, except `known_hosts`, `allowed_signers` and up to 100 `*.pub` files |
| AWS, Azure, Okta, GnuPG | `~/.aws`, `~/.azure`, `~/.okta`, `~/.gnupg` |
| Google Cloud | `~/.config/gcloud` |
| Vault, Terraform | `~/.vault-token`, `~/.terraform.d/credentials.tfrc.json`, `~/.terraformrc` |
| Claude Code | `~/.claude/.credentials.json` |

* **To open one**, name it in `filesystem.allowRead`: `"~/.aws"`, or only
  `"~/.aws/config"`. A folder above (`"~/"`) opens none. `"credentials": {"preset":
  "none"}` opens them all. Every sandboxed command can then read them.
* `allowRead` also opens a path inside a folder that `denyRead` hides. For the same
  path `denyRead` wins. OnlyBash's own keys stay hidden whatever it says.
* **Close the folder, not the file.** A hidden folder stays hidden whatever changes in
  it. A single file is hidden together with its folder, in which commands then see
  everything else that was there when they started. That is not possible for a file
  directly in your home folder (`~/.netrc`, `~/.vault-token`, `~/.terraformrc`), in or
  above a folder where commands write or work, or in one with more than 100 entries.
  There only the file itself is covered: if another program replaces it while a command
  runs, or makes it only then, that command can read the new one. The next command
  cannot. Keep such a secret in a folder of its own and name that in `denyRead`.
* **git over SSH** needs `sandboxNetwork` on and your key: put the key file, and
  `~/.ssh/config` if you have one, in `allowRead`, or let the agent ask to run that
  command outside. A sandboxed command cannot use an ssh agent: its socket is
  hidden, as every other.
* **Not hidden**, because everyday commands use them: the logins of npm, the GitHub
  CLI, git over HTTPS, Docker and Kubernetes, and whatever is kept elsewhere. Add
  those to `denyRead`.
* A login is readable where you start OnlyBash in its folder or let commands write
  to it. Inside your workspace it may not be a symbolic link: a command could move it.
* **Managed settings.** You can open what is hidden by default, except that a managed
  `preset: "standard"` is final, and with a managed `denyRead` only the managed
  `allowRead` counts. A project's settings and `--settings` cannot open anything that
  your own keep hidden.
* With [`/sandbox`](tui.md) these keys count from your settings too, if the object
  there has a `mode` (`"off"` will do).

### Restricted conversations

`--restricted`, or `ONLYBASH_RESTRICTED=1`, is for a program that has the agent work on files it
does not trust, such as a test harness:

* The agent has the tools for files, images, its to-do list, questions, plans and subagents. What
  starts a command or goes to the network is left out; `--tools "Read,Bash"` gives `bash` back, and
  `WebFetch` and `WebSearch` in the same way. The other tools cannot be given back.
* The file tools and `@` mentions stay in the working folder and those of `--add-dir`, in every
  permission mode and whatever a rule allows. Where a link leads counts. `.git`, `.onlybash`,
  `.claude` and `.mcp.json` can be read and not written, as programs are started from there. A folder
  with `HEAD`, `objects`, `refs` and a `config` is a repository to git under any name: if you run git below
  such a folder afterwards, set `safe.bareRepository` to `explicit`.
* Only the managed settings and `--settings` count, except for what the server needs to reach
  the model: provider, address and key. `customHeadersHelper` runs for such a conversation too. Skills, commands, plugins, agents of files, instruction files, notes,
  schedules, workflows and language servers are left out, and no messages of other agents come or go.
* **The servers of `--mcp-config`, the hooks of `--settings` and the managed hooks do run, outside the
  sandbox:** you gave them. They are not held back by any of this.
* `bypassPermissions` ends the start with a message.
* With `bash`, commands run in the [sandbox](#command-sandbox) whatever the settings say, without the network
  unless `sandboxNetwork` in the managed settings or in `--settings` is `true`. None can ask to leave it, and
  `sandbox.excludedCommands` does not count, wherever it is set. Where there is no sandbox, nothing runs. **The sandbox confines what commands write. They can read
  what you can**, except for logins and what `denyRead` names.

The conversation stays restricted: when it is resumed, also without the flag, in its copies
and in its subagents. Of the other flags, such as `--disallowedTools`, that holds only in the
background ([the table](tui.md#flags-when-you-open-a-conversation-again)). A server that is older than this flag is refused. An older OnlyBash that opens
the conversation later does not know of it.

### OnlyBash's own folder

Sandboxed commands and the agent's file tools see only this of `~/.onlybash`, and
cannot write it:

* `settings.json`, `settings.local.json`, `settings.example.json`, `keybindings.json`, and
  every `*.md` and `*.sh`;
* the folders `agents`, `bin`, `ca`, `commands`, `crashes`, `debug`, `hooks`, `output-styles`,
  `pasted`, `projects`, `received`, `rules`, `scripts`, `sessions`, `skills`, `tasks`, `themes`, `workflows`
  and `worktrees`, and `plugins` without the saved secret options;
* what `onlybash doctor` and `onlybash config` read: `hook-approvals.json`, `mcp-approvals.json`,
  `folder-trust.json`, `last-version.json`, `daemon.lock` and `daemon.log`;
* `sandbox`, an empty folder in which OnlyBash tests that the sandbox refuses a write.

Everything else is hidden, also when it is replaced or first made while a command runs:
the logins and keys (`auth.json`, `mcp-auth.json`, `daemon/`, `plugins/options.json`),
the history of your prompts and the file snapshots. To show commands something more, name
it in `filesystem.allowRead`; the logins and keys stay hidden. An `apiKey` in
`settings.json` can be read: use `onlybash auth login` or `apiKeyEnv` instead.

### Allowed hosts

With the sandbox on and `sandboxNetwork` not set, commands connect only to the hosts in
`sandbox.network.allowedDomains`. Every other host is refused at once, with a message
that names the setting.

* **After the turn** a note above the prompt offers the host that was refused last:
  `ctrl+x o` allows it for this session, `ctrl+x y` always, in your `settings.json`.
  The agent is then told to run again what needs it. `/permissions`, Recently blocked,
  has all of them. Restarting the daemon forgets what was allowed for a session.
* **Nobody is asked** in `-p` and in the background: the host stays refused, and the
  message says what to add to `allowedDomains`. One that a subagent wanted is in
  `/permissions`. Bypass mode does not open hosts either.
* **An entry** is a host (`example.com`, only that one), `*.example.com` for everything
  below it, or an address, with `:443` for one port only. `deniedDomains` wins over
  `allowedDomains`. The lists of your settings and the managed ones are added up. A
  project's are not used, and `--settings` can deny a host but not allow one that a
  sandbox of yours does not.
* **How it works.** Each command has a network of its own with nothing in it but a
  proxy of OnlyBash, which `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY` name. git over
  HTTPS, curl, npm, pip and go use it. Programs that do not, such as `ssh`, `dig` and
  most database clients, cannot connect: let the agent ask to run them outside, or set
  `sandboxNetwork`. A server that a command starts can be reached by that command only,
  and Unix sockets cannot be used.
* The proxy goes by the name a program asks for and does not look into encrypted
  traffic, so allow only hosts you trust with what a command can read. A name that leads
  to this computer needs its address in the list too, such as `127.0.0.1:3000`. Without
  a port, `127.0.0.1` opens every server on this computer, also when you allow it after a turn.
* With `sandboxNetwork: true` everything is open; with a `deniedDomains` list then too
  everything but those and this computer's own addresses, through the same proxy.
* Not with `"backend": "landlock"`, where the network is on or off, nor for a command in
  a read-only sandbox in plan mode, which has none.

### Only listed hosts

Two keys of `sandbox.network` close every host that is not listed. Nobody is asked: no
note offers the host, `/permissions` lists it with the reason, and what you allowed
earlier in the conversation no longer counts.

```json
{
  "sandbox": {
    "mode": "workspace-write",
    "network": { "strictAllowlist": true, "allowedDomains": ["github.com"] }
  }
}
```

* **`strictAllowlist`** counts in your own settings, the managed ones and `--settings`.
  `true` in one of them stays, whatever the others say. The hosts are those in the
  `allowedDomains` of your settings and the managed ones. In `--settings` the key may
  stand alone: a sandbox that your settings turn on stays on and gets it.
* **`allowManagedDomainsOnly`** counts in the managed settings only. The hosts are then the
  `allowedDomains` there and the `WebFetch(domain:…)` rules in their
  `permissions.allow`; yours do not count. `deniedDomains` count from everywhere.
* In a project's settings both do nothing, and the start names them.
* They go before `sandboxNetwork: true` and an agent's `sandbox.network`. With `"backend":
  "landlock"`, where hosts cannot be told apart, commands have no network at all.
* Where there is no sandbox no command runs, also when `"enabled": true` is in one file and the
  key in another. Only a written `"failIfUnavailable": false` lets commands run there, with every host open.
* A change of these settings counts from the next turn on; the turn that runs keeps what it began with.
* They are about commands in the sandbox. `WebFetch` follows its own permission rules. A
  command that [leaves the sandbox](#leaving-the-sandbox) reaches every host: an administrator who wants
  no way out sets `allowUnsandboxed: false` (which ends the users' `excludedCommands` too), `failIfUnavailable: true` and a `mode` too.
  Docker, MCP servers, hooks and commands you type yourself are not covered.

### What is confined

The sandbox is about what the agent runs. When it cannot confine a command, that command
does not run (but see [`failIfUnavailable: false`](#only-listed-hosts)).

| What runs | Confined | Why |
| --- | --- | --- |
| The agent's `bash` commands, also in the background, and its file tools | yes | |
| Those of subagents, teammates, `/subtask`, the agents of a workflow, goal checks | yes | they have the policy of their conversation |
| Those of a schedule's run | yes | it is a turn like any other |
| `` !`command` `` in a skill or a command file | yes | |
| The `bash` tool that `onlybash mcp serve` offers | yes | |
| A command that you or a `BashUnsandboxed` rule [let out](#leaving-the-sandbox) | **no** | that is what was asked |
| A command that [`excludedCommands`](#commands-that-stay-out) names | **no** | your settings say so |
| Hooks and the monitors of plugins | **no** | they are your own programs, or were approved, and often need what the agent may not have |
| MCP servers over stdio, language servers | **no** | the same; what the agent asks them to do is not confined either. Permission rules such as `mcp__server__*` hold |
| The status line, `fileSuggestion`, `apiKeyHelper`, `customHeadersHelper` and other commands in settings | **no** | the same |
| `!` and what you type in your own shell | **no** | it is you |
| Commands with `"executor": "docker"` | by the container | the `sandbox` settings do not count |

### Commands that stay out

Some programs do not work in the sandbox, `docker` for one. `sandbox.excludedCommands` runs them
outside it, without the agent asking for that:

```json
{"sandbox": {"mode": "workspace-write", "excludedCommands": ["docker compose *"]}}
```

* An entry is what stands in the brackets of a `Bash(…)` rule. Without `*` it is exact: `docker`
  is `docker` alone, `docker *` is `docker` with or without arguments.
* The entries must cover **every** command of a call. `npm ci && docker build .` stays in the
  sandbox with `docker *` alone.
* These stay in it whatever the entries say: `sudo`, `eval`, `xargs`, `unshare`, `exec`, `source`; `cd`, `pushd`
  and `popd`; `$(…)`, backquotes, `(…)`, loops and conditions; redirections other than `2>&1`; a
  backslash outside quotes, except at the end of a line; a name from a variable; variables set
  before the program that may change what runs; `git clone`, `init`, `worktree` and `bundle` with a
  path that is absolute or has `~`, `..` or a variable. A full path (`/usr/bin/docker`) needs an entry of its own.
* The command goes through your permission rules and the permission mode like any other, and
  `autoAllow` does not count for it. A `deny` or `ask` rule for `BashUnsandboxed` that matches keeps it in the sandbox.
* In a [restricted conversation](#restricted-conversations) the list does not count.
* **It is no protection.** Such a command has all your rights, and may run files that the agent
  wrote before. Try `filesystem.allowWrite` and [hosts](#allowed-hosts) first, and keep an entry as narrow as the program allows.
* It counts in your own settings, the managed ones and, where these turn no sandbox on, `--settings`; the lists are added up. Unlike in
  Claude Code a repository's list does nothing. The managed settings end the users' lists with
  `"allowManagedExcludedCommandsOnly": true` or `"allowUnsandboxed": false`.
* `onlybash mcp serve` and commands in a skill's text do not use it. `/sandbox` shows the list.

### Leaving the sandbox

While the sandbox is on, the agent can ask to run one command outside it, with
a one-sentence reason (PRD-061). You see the command (`PgDn` shows the rest of a
long one) and the agent's words, and
answer `Yes, this once` or `No`. The answer covers that one call: the same
command asks again, and subagents and goal checks do not inherit it.

| Mode | A command outside the sandbox |
| --- | --- |
| `manual`, `acceptEdits`, `auto` | asks you; with nobody to ask (`-p`) refused |
| `bypassPermissions`, `dontAsk` | refused without asking |
| `plan` | refused |

* API tasks with an approval queue put the request there; `approval_policy:
  "never"` refuses. `--permission-prompt-tool` is not asked: it is not a person.
* **Rules.** `"allow": ["BashUnsandboxed(git push *)"]` approves without asking,
  in every mode but plan, except [dangerous removals](#dangerous-removals). It covers one simple command: anything with
  `; & | < > ( ) $`, a backquote, a backslash or a newline outside single quotes
  (a newline anywhere) asks instead. It counts in your own settings, managed
  settings and `--allowedTools`, not in a project's files. `Bash(…)` allow rules,
  "don't ask again" answers and hooks never approve it; a `deny` rule for `Bash`
  or `BashUnsandboxed` always refuses it (without a pattern, the agent is not
  offered the choice), from an
  [agent file](agents.md#fields)'s `disallowedTools` too. Avoid patterns for shells,
  interpreters and wrappers (`BashUnsandboxed(python *)`): they allow anything.
* **What you approve** runs with all your rights, and may run files that a
  sandboxed command wrote before: `make install` runs the workspace's Makefile.
* `"allowUnsandboxed": false` removes the choice; a managed `false` is final.

`"autoAllow": true` drops prompts for commands that stay inside. `manual` and
`acceptEdits` run them, except destructive ones (`rm -rf` …), which still ask;
`auto` no longer refuses writes outside and network use by their text, since the
kernel stops them; `plan` runs any command in a read-only sandbox without
network. `ask` and `deny` rules still apply and `dontAsk` is unchanged. It is
ignored with `"backend": "landlock"`. `"protectGit": "all"` is recommended with it.

A command that fails in the sandbox tells the agent so:
`"sandbox": {"mode": "workspace-write", "network": false, "likely_denied": true}`.
`likely_denied` is a guess from the error text. When it is true and the workspace
is a subfolder of a repository whose `.git` is read-only, `git` says so and where
to start OnlyBash instead.

## Claude Code parity

The whole comparison, commands, flags, tools and hooks included, is in
[parity.md](parity.md). Every key of Claude Code's `settings.json` is accepted. These work:

| Claude Code key | In OnlyBash |
| --- | --- |
| `customHeadersHelper` | the same, for the active provider only ([Headers from a command](#headers-from-a-command)) |
| `model`, `fallbackModel`, `env`, `apiKeyHelper`, `awsAuthRefresh`, `awsCredentialExport`, `gcpAuthRefresh`, `availableModels` | the same |
| `permissions` (`allow`, `ask`, `deny`, `defaultMode`, `additionalDirectories`, `disableBypassPermissionsMode`, `disableAutoMode`, `denyInsteadOfPrompting`) | the same (above); `disableAutoMode` also at the top |
| `autoMode` (`environment`, `allow`, `soft_deny`, `hard_deny`, `classifyAllShell`) | the same: [Auto mode](#auto-mode) |
| `permissions.blockReadsOutsideWorkingDirectories`, `permissions.blockWritesOutsideWorkingDirectories` | the same, for commands too: [Keep the agent in the project](#keep-the-agent-in-the-project) |
| `allowManagedPermissionRulesOnly` | the same, in the managed settings only: [Only the administrator's rules](#only-the-administrators-rules) |
| `allowedMcpServers`, `deniedMcpServers`, `allowManagedMcpServersOnly` | the same, except for a list of allowed servers in a repository: [Which servers may start](skills-and-mcp.md#which-servers-may-start) |
| `strictKnownMarketplaces` (or `allowedMarketplaces`), `blockedMarketplaces` | the same, in the managed settings only; they hold for a plugin installed from an address or folder too: [plugins.md](plugins.md#what-an-administrator-allows) |
| `deniedModels`, `requiredMinimumVersion` | the same, in the managed settings only. The version is OnlyBash's: an older one does not start a conversation, `onlybash update` still works |
| `channelsEnabled`, `allowedChannelPlugins` | in the managed settings only: `false` turns [channels](skills-and-mcp.md#channels) off, and a list allows only those plugins and no `server:`. Unset, a person may use any; Claude Code has a list of its own |
| `strictPluginOnlyCustomization` | the same, in the managed settings only: [Only what plugins bring](#only-what-plugins-bring) |
| `disableBundledSkills` | the same: none of the [skills that come with OnlyBash](skills-and-mcp.md#bundled-code-review-and-security-review) |
| `sandbox.enabled`, `sandbox.failIfUnavailable` | the same ([Command sandbox](#command-sandbox)) |
| `sandbox.excludedCommands`, `allowManagedExcludedCommandsOnly` | the same, but not from a repository ([Commands that stay out](#commands-that-stay-out)) |
| `sandbox.network.allowedDomains`, `deniedDomains` | the same, from your settings and the managed ones ([Allowed hosts](#allowed-hosts)) |
| `sandbox.network.strictAllowlist`, `allowManagedDomainsOnly` | the same ([Only listed hosts](#only-listed-hosts)) |
| `sandbox.filesystem.allowRead`, `sandbox.credentials.preset` | the same, from your settings and the managed ones ([Hidden logins](#hidden-logins)) |
| `autoCompactEnabled`, `autoCompactWindow`, `promptCacheTtl` | read as `autoCompact`, `autoCompactTokens`, `promptCacheTTL` |
| `mcpServers`, `enableAllProjectMcpServers`, `enabledMcpjsonServers`, `disabledMcpjsonServers` | the same |
| `disabledMcpServers` | other servers that are off, by name: `/mcp disable` writes it |
| `skillOverrides` | the same |
| `language` | the same; it holds for the conversation, not for subagents, which answer the model |
| `attribution`, `includeCoAuthoredBy` | OnlyBash adds no line of its own, so unset leaves it to the model; a text or `""` is an instruction to the model, not a check. `sessionUrl` is accepted and means nothing here |
| `claudeMd`, `claudeMdExcludes` | the same ([Project memory](#project-memory)) |
| `companyAnnouncements`, `respectGitignore`, `fileSuggestion`, `copyFullResponse`, `copyOnSelect` | the same |
| `useAutoModeDuringPlan` | the same: [Plan mode](#plan-mode) |
| `bashEditDiffEnabled` | the same, from the [file snapshots](tui.md#what-a-command-changed): also outside Git, and only in the folder OnlyBash was started in |
| `bashOutputMaxChars` | the same, except that it holds for failed commands too; it goes before `BASH_MAX_OUTPUT_LENGTH` |
| `preferredNotifChannel` | the same, except that `auto` never rings the bell in Terminal.app ([Notifications](tui.md#notifications)) |
| `axScreenReader`, `prefersReducedMotion` | the same ([Accessibility](tui.md#accessibility)) |
| `spinnerTipsOverride`, `footerLinksRegexes`, `externalEditorContext`, `idleCompaction`, `spellcheck` | the same ([Screen settings](tui.md#screen-settings)); `externalEditorContext` stands in `settings.json` here |
| `spinnerVerbs`, `spinnerTipsEnabled`, `showTurnDuration`, `timeFormat`, `timeZone`, `terminalProgressBarEnabled`, `terminalTitleFromRename`, `showNotificationPreviews`, `emojiCompletionEnabled`, `showClearContextOnPlanAccept`, `viewMode`, `autoScrollEnabled`, `wheelScrollAccelerationEnabled`, `maxProseWidth`, `syntaxHighlightingDisabled`, `respondToBashCommands` | the same ([Screen settings](tui.md#screen-settings)) |
| `verbose` | the same, except that long output is still cut ([Screen settings](tui.md#screen-settings)) |
| `promptSuggestionEnabled`, `awaySummaryEnabled` | the same, except that suggestions are off until you turn them on ([Suggested next prompt](tui.md#suggested-next-prompt), [Recap](tui.md#recap)) |
| `autoContinueAtUsageLimit` | the same, with any provider that says when the limit ends ([When a rate limit stops the turn](tui.md#when-a-rate-limit-stops-the-turn)) |
| `askUserQuestionTimeout` | the same ([Questions that nobody answers](tui.md#questions-that-nobody-answers)) |
| `effortLevel`, `modelSettings.MODEL.effortLevel` | the same ([Reasoning effort](#reasoning-effort)); `modelSettings.MODEL.autoCompactWindow`, a number of tokens or `"auto"`, is that model's window ([Compaction](#context-output-cap-prompt-caching-compaction)) |
| `alwaysThinkingEnabled` | the same ([Without thinking](#without-thinking)) |
| `showThinkingSummaries` | the same ([What Claude thinks](#what-claude-thinks)) |
| `defaultShell` | the same, but not from a repository; unset it is `$SHELL` ([Screen settings](tui.md#screen-settings)) |
| `disableWorkflows`, `enableWorkflows` | the same; workflows are on unless one of them turns them off ([workflows.md](workflows.md#limits)) |
| `maxEffortLevel`, `modelSettings.MODEL.maxEffortLevel` | the same ([A limit for the effort](#a-limit-for-the-effort)) |
| `pluginConfigs` | the same, from your settings and the managed ones; sensitive values are kept apart ([plugins.md](plugins.md#options)) |
| `enabledPlugins`, `extraKnownMarketplaces` | the same, except that a project's settings only suggest ([plugins.md](plugins.md)) |
| `hooks`, `disableAllHooks`, `allowManagedHooksOnly`, `allowedHttpHookUrls`, `httpHookAllowedEnvVars` | the same format; nothing runs before you approve it ([Hooks](#hooks)) |
| `$schema` | ignored, as in Claude Code |

The rest belong to Claude Code features OnlyBash does not have
(cloud and claude.ai options, `otelHeadersHelper`…).
They are accepted so a shared file loads, and `onlybash config` lists them
under "Ignored Claude Code keys". The complete list is
[research/claude-code-settings/settings-keys.txt](../research/claude-code-settings/settings-keys.txt).

Those that restrict something are also named when a conversation starts (with `-p`
on stderr), by `onlybash config check` and by `onlybash doctor`, each with its file or `--settings`:

| Not supported | Use instead |
| --- | --- |
| `requiredMaximumVersion` | install the version that you allow |
| a name in `strictPluginOnlyCustomization` that is none of `skills`, `agents`, `hooks`, `mcp` | correct it: it locks nothing |
| a key for the managed settings in another file | the managed file |
| an entry of `allowedMcpServers` or `deniedMcpServers` that does not have exactly one of `serverName`, `serverCommand`, `serverUrl` | correct it: it matches nothing |
| a `maxEffortLevel` that is no level (in the managed settings it stops every turn) | `low`, `medium`, `high`, `xhigh` or `max` |
| `disableAutoMode` or `disableBypassPermissionsMode` with another value than `"disable"` | `"disable"` |
| a `defaultMode` that does not exist | `auto`, `default`, `acceptEdits`, `plan`, `dontAsk` or `bypassPermissions` |
| a value of `skillOverrides` that is empty or does not exist | `on`, `name-only`, `user-invocable-only` or `off` |
| `remoteHosts.NAME.maxSessions` below 0 | the number of sessions that you allow |
| a managed `requiredMinimumVersion` that is no version | a version such as `1.2.3` |
| a `PreToolUse` hook on `Edit` or `Write` that must see every change | a `deny` rule such as `Edit(.env)`; [such hooks](#hooks-on-edit-and-write) hear only of files that a command names |


## Hooks

A hook is a shell command OnlyBash runs, a URL or an MCP tool it calls, or a question to a model,
at a point in a turn or a session; it can refuse, allow or change what happens, or give the model context. The `hooks` block is Claude Code's:

```jsonc
{
  "hooks": {
    "PreToolUse": [
      { "matcher": "Bash",
        "hooks": [ { "type": "command", "command": "\"$CLAUDE_PROJECT_DIR\"/scripts/check.sh",
                     "if": "Bash(git push *)", "timeout": 30, "onFailure": "block" } ] }
    ]
  }
}
```

| Event | When | What exit 2 (or `"decision": "block"`) does |
| --- | --- | --- |
| `PreToolUse` | before a tool call | refuses the call; stderr is the reason |
| `PreSkillShellCommand` | before a [command that a skill runs](skills-and-mcp.md#commands-in-a-skill) while it loads | the command does not run; the skill loads without it, and the model reads the reason |
| `PermissionRequest` | before a permission prompt, also in `-p` | denies it; with `"interrupt": true` beside `"behavior": "deny"` the turn ends, too |
| `PostToolUse`, `PostToolUseFailure` | after a call; `PostToolUseFailure` in place of the other one when the tool failed or a command ended with an exit code (1 of `grep`, `rg`, `find`, `diff` and `test` is an answer, no failure) | tells the model; the call is not undone |
| `UserPromptSubmit` | before a prompt is read | drops the prompt; a task's first prompt fails the task |
| `UserPromptExpansion` | when you type `/NAME` of a skill or command | drops the prompt, as above; what the hook prints is context for the model |
| `PermissionDenied` | when auto mode refuses a call, not for a deny rule | nothing |
| `SubagentStart` | before a subagent works | nothing; its `additionalContext` is added to the subagent's prompt |
| `Stop`, `SubagentStop` | before a run ends | keeps it going, at most 8 times in a row (`ONLYBASH_STOP_HOOK_BLOCK_CAP`; a tool call resets the count) and 50 times in all |
| `StopFailure` | when the model's API fails and that ends the turn, in place of `Stop` | nothing |
| `Setup` | with `--init`, `--maintenance` or `--init-only`, before `SessionStart` | nothing; what the hook prints and its exit code count for nothing |
| `SessionStart` | with the first prompt of a conversation, and after a compaction | nothing; what the hook prints is context for the model |
| `PreCompact` | before `/compact` or automatic compaction | stops it; what the hook prints is an instruction for the summary |
| `PostCompact` | after a compaction | nothing |
| `InstructionsLoaded` | for each instruction file, when a conversation starts or a file loads later | nothing; nobody waits for it |
| `SessionEnd` | when you leave a conversation | nothing |
| `Notification` | when OnlyBash waits for you | nothing |
| `PostToolBatch` | after all tool calls of one answer, before the next request | ends the turn; you and the model read the reason |
| `Interrupt` | when you stop a turn of the main agent, also by saying no to a permission prompt | nothing; nobody waits for it |
| `PreModelSwitch` | before `/model` changes the model of a conversation | keeps the model; you read the reason |
| `PostModelSwitch` | after it | nothing; what the hook prints is context for the model, with your next prompt |
| `TaskCreated`, `TaskCompleted` | when an agent adds a task to the list of an [agent team](agents.md#agent-teams), or sets one completed; `TaskCompleted` also when a teammate is about to stop with a task in progress | takes the task back, or leaves it open; the agent reads the reason, and a teammate goes on working |
| `TeammateIdle` | when a teammate of an [agent team](agents.md#agent-teams) is about to go idle | the teammate reads the reason and goes on working |
| `CwdChanged` | with the first prompt after `/cd` | nothing |
| `DirectoryAdded` | after `/add-dir` added a folder | nothing; nobody waits for it |
| `Elicitation` | when an MCP server [asks you something](skills-and-mcp.md#questions-of-a-server) | declines it; you are not asked |
| `ElicitationResult` | after you answered, before the server hears it | the server hears `decline` |
| `MessageDisplay` | while an answer appears on the screen | nothing: the text is shown as it is |
| `FileChanged` | when one of the files it names changed | nothing |
| `ConfigChange` | when a settings, skill or agent file changed | you are told; the change stays |
| `WorktreeCreate` | in place of git, when a worktree is needed | nothing starts (any other exit code but 0, too) |
| `WorktreeRemove` | when the agent removes a worktree that a `WorktreeCreate` hook made | the folder stays, if it is still there (any other exit code but 0, too) |

**Nothing runs before you approve it**, wherever it is written: your own
`~/.onlybash/settings.json`, a project's shared or local file. This holds in
the TUI, with `-p`, in background sessions and in the daemon. An approval
covers exactly the definitions and the scripts their command lines name; an
edit to either withdraws it. Approve with `/hooks` or:

```console
onlybash hooks list                 # what applies here, and its state
onlybash hooks approve              # .onlybash/settings.json: shows it, then asks
onlybash hooks approve --user       # ~/.onlybash/settings.json
onlybash hooks approve --file settings.json --hash sha256:…   # CI: only if unchanged
onlybash hooks deny                 # refuse
onlybash hooks revoke               # forget the decision
```

Decisions are in `~/.onlybash/hook-approvals.json`, shared by a repository's
worktrees, and count from the next run. Files a script loads in turn are not
checked, and a project's hook pins only scripts inside the project: the ones
under "Scripts this approval pins". Your own hooks pin scripts in your home
folder; one that names a script in whatever project is open cannot be pinned,
and the approval text says so.
`--require-hooks` fails a run whose hooks would not all run, for unattended
runs that rely on a guard.

Administrators: hooks in the managed settings run without an approval, but
only with `"enableHooks": true` there. `allowManagedHooksOnly` (managed) turns
everyone else's off, plugins' included. `disableAllHooks` turns off every hook in the managed
file, user and project hooks in the user's file, and only its own in a
project's file.

**HTTP hooks** send the same JSON to a URL as a POST request:

```jsonc
{ "type": "http", "url": "https://hooks.example.com/check", "timeout": 30,
  "headers": { "Authorization": "Bearer $HOOK_TOKEN" }, "allowedEnvVars": ["HOOK_TOKEN"] }
```

- A 2xx answer with a JSON object counts as a command's output does, an empty one
  as success. Anything else (another status, other text, no connection, the
  timeout) is a warning you see, and the action goes ahead unless the hook has
  `"onFailure": "block"`. Exit codes have no counterpart: to refuse, answer with
  `permissionDecision` or `decision`.
- The approval shows the URL, the names of the headers and the variables they may
  hold. A header gets only variables in `allowedEnvVars`; any other is empty. They
  are read from the environment the daemon was started in: after a change, run
  `onlybash restart`.
- Redirects are not followed, and a URL with a user name or password is not valid.
  An address in your own network, `localhost` included, is allowed: the approval names
  it, and nothing else is reached.
- The value of a variable is not in a message, an event or a log. If the server
  repeats it, `[$NAME]` stands there.
- `allowedHttpHookUrls` limits the URLs (`*` is any text:
  `["https://hooks.example.com/*", "http://localhost:*"]`), `httpHookAllowedEnvVars`
  the variables; an empty list allows nothing. Your own and the managed settings are
  merged. A project's list counts only where those have none, so it can limit and
  never add. For hooks in the managed settings only the managed lists count.

**Async hooks.** A command with `"async": true` is started and not waited for. When it ends
with exit code 0, the agent reads the `additionalContext` and `systemMessage` of the JSON
it printed, alone or on a line of its own, with the next request: during the turn, or with
your next prompt. You do not see them, and they start no turn. A `SessionStart` hook that
says what the conversation has already is not repeated. Anything else it prints, and
`onFailure`, count for nothing. It goes on after
the turn, until its `timeout` (600 seconds without one), and is ended with the
conversation (with `-p`, when the answer is there) and with the daemon. An async
`SessionEnd` hook runs on after the conversation. At most 16 run at once; more of
them wait.

With `"asyncRewake": true` (which implies `async`) the agent is told when the command ends
with exit code 2: it reads stderr, or stdout when stderr is empty, and a session that is
idle starts a turn for it. After `SessionEnd` there is no one to tell.

**MCP tool hooks** call a tool of an MCP server that the conversation is connected to:

```jsonc
{ "type": "mcp_tool", "server": "security", "tool": "scan_file",
  "input": { "path": "${tool_input.file_path}" }, "onFailure": "block" }
```

- `${...}` in the texts of `input` is a value of the hook's JSON input. A path that is not
  there leaves nothing.
- `server` is the name in `/mcp`, `plugin:PLUGIN:SERVER` for a plugin's. A hook connects
  and approves no server: one that you did not approve is not there for it.
- The tool is called without a permission prompt; the hook's approval names server, tool and input.
- An answer that is one JSON object counts as a command's output does. Other text counts for
  nothing. A tool that fails, a server that is not connected and the timeout (600 seconds, 30
  for `UserPromptSubmit`) are a warning, and the action goes ahead unless the hook has
  `"onFailure": "block"`. With that, an answer that is not empty and holds no decision fails, too.
- They run on the events of a turn, `Elicitation`, `ElicitationResult`, `SessionStart`,
  `StopFailure`, `SubagentStart` and `InstructionsLoaded`. Elsewhere no server is at hand, and they are listed as unsupported.

**Prompt hooks** ask a model for a yes or a no:

```jsonc
{ "type": "prompt", "prompt": "Are all the tasks of the user done? $ARGUMENTS", "timeout": 30 }
```

- `$ARGUMENTS` is the hook's JSON input; without it the input follows the prompt. `\$` is a
  dollar sign.
- `model` is one you could name in an [agent file](agents.md), of the conversation's provider;
  without it the conversation's model answers. **Each question costs tokens**; they count in
  the session's cost and in a budget.
- They run on `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`,
  `PermissionRequest`, `PermissionDenied`, `UserPromptSubmit`, `UserPromptExpansion`, `Stop`,
  `SubagentStop`, `TaskCreated`, `TaskCompleted` and `TeammateIdle`.
- A no does what `"decision": "block"` does, with the model's reason. On `PreToolUse`,
  `PostToolUse`, `TeammateIdle` and `TaskCompleted` (when a teammate is about to stop) it also ends the turn;
  with `"continueOnBlock": true` the agent goes on with the reason. On `PermissionRequest` and
  `PermissionDenied` it does nothing. For `Stop`, a model that finds the condition can never be
  met lets the run end.
- No answer within `timeout` (30 seconds), an error, or an answer that is no verdict is a
  warning, and the action goes ahead: `onFailure` has no effect here. A model can be talked
  into a yes by what it reads. For a rule that must hold, use a command.

**A subagent looks into it.** `"type": "agent"` takes the same `prompt` and `model`, and
starts a subagent that can use tools before it gives the same verdict:

```jsonc
{ "type": "agent", "prompt": "Run `npm test`. Did all tests pass? $ARGUMENTS", "timeout": 120 }
```

- It works in the mode `dontAsk`: it may read, and run what your allow rules allow, such as
  `Bash(npm test *)`. What needs an approval is refused, whatever the mode of the conversation.
  It has the tools for reading, commands and the web, and none for MCP servers, for changing files, for other
  agents or for messages.
- It has 60 seconds without `timeout`, and at most 50 turns. You see it like any subagent, and
  it costs like one: on `PostToolUse` or `PreToolUse` one for every tool call that matches.
- A no goes back to the agent with the reason, as with `"continueOnBlock": true`. When it
  gives no verdict or runs out of time, everything goes on.
- It runs on the events of `prompt` hooks but `PermissionRequest`. For its own tool calls your
  other hooks run; `agent` hooks do not, and it starts no subagent.

**What the input says.** Next to the event's own fields, every hook gets these when
they are known: `agent_id` (in a subagent), `agent_type` (the subagent's name, or
that of `--agent`), `effort` (`{"level": "high"}`), `context_window`
(`{"context_window_size": 200000}`, from the provider's list of models) and
`scratchpad_dir`, the session's folder for temporary files. `UserPromptSubmit` gets
`attachments` when you sent pictures or PDF files with the prompt: `type` (`image` or
`document`), `media_type` and `file_path`, the copy that the session keeps. Files named with `@` are not in it.

| Event | Further fields |
| --- | --- |
| `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `PermissionDenied` | `tool_name`, `tool_input`, `tool_use_id`; for a tool of an MCP server also `mcp_server`: its `name`, and in `source` where its definition came from (`user`, `project`, `local`, `plugin`, `dynamic` for `--mcp-config`, `managed`, `agent`). Trust the `source`: anybody can choose a name |
| `PermissionRequest` | `permission_suggestions`: the rule that the prompt offers to save, as `[{"type": "addRules", "rules": [{"toolName": "Bash", "ruleContent": "npm test:*"}], "behavior": "allow", "destination": "localSettings"}]`; left out when it offers none |
| `PostToolUse`, `PostToolUseFailure` | `tool_response`, `duration_ms`; after a failure `error` (of a command: `Exit code N`, then its output) and `is_interrupt`, always `false`: a call that was stopped runs no hook |
| `Stop`, `SubagentStop` | `stop_hook_active`, `last_assistant_message`; `background_tasks`, what still runs for the conversation (`id`, `type`: `shell`, `subagent`, `workflow`, `monitor`, `teammate` or `MCP task`; `status`, `description`, and `command`, `agent_type` or `name`); `session_crons`, its reminders (`id`, `schedule` as a cron expression, `recurring`, `prompt`). `schedule` is left out for an interval that cron cannot say, such as 7 minutes. Texts have at most 1,000 characters |
| `SubagentStop` | `agent_transcript_path`, the subagent's own transcript; `transcript_path` is that of the conversation |
| `SessionStart`, `UserPromptSubmit` | `session_title`, when you or a hook gave the conversation a name |

**Ending the turn.** `{"continue": false, "stopReason": "…"}` ends the turn after the hook, on `PreToolUse`,
`PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`, `Stop` and `SubagentStop`; in a subagent only the
subagent's. You read the `stopReason`. On `Stop` it wins over a hook that blocks and over exit code 2. A tool call
that has not run yet does not run (in Claude Code it does, unless the hook also denies it).
`UserPromptSubmit` and `UserPromptExpansion` drop the prompt.

**What a hook can answer**, in `hookSpecificOutput`:

- `additionalContext` (`Stop`, `SubagentStop`) is one more instruction before the end, such as `Run the tests`:
  the agent goes on with it, within the limits of a hook that blocks. You see it, too.

- `displayContent` (`MessageDisplay`) is shown in place of `delta`, the lines that came since the last call; `""`
  shows nothing. In the terminal the hook runs each time lines are complete, and the text waits for it, at most
  its `timeout` (10 seconds unless you set another). With `-p` it runs once, with the whole message: what is
  printed, also as `json` and `stream-json`, is what the hook made of it. `index` counts the calls for one
  `message_id`, `final` marks the last one, whose `delta` can be empty, and `turn_id` names the turn. Only the
  look changes: the transcript, the model, `/copy`, the API's `output` and a conversation that you open again
  have the original, and so has the verbose view. It is no way to keep a text from somebody. When the hook
  fails or takes too long you see the original, and only `--debug` tells why. It has no matcher and does
  not run for subagents; `systemMessage` and `continue` do nothing. Without such a hook nothing waits. This one takes the
  asterisks and backquotes out:

  ```json
  {"hooks": {"MessageDisplay": [{"hooks": [{"type": "command",
    "command": "jq '{hookSpecificOutput: {displayContent: (.delta | gsub(\"[*`]\"; \"\"))}}'"}]}]}}
  ```
- `updatedToolOutput` (`PostToolUse`) takes the place of the tool's output for the
  model: an object with the tool's fields, such as `{"stdout": "[redacted]"}`. Text
  or a list is put in `output`. Pictures of the call are left out. You still see the
  original, and what the call did stays done. With two such hooks the last one in
  the settings counts.
  For a tool of an MCP server the older name `updatedMCPToolOutput` works, too.
- A hook's yes does not count for a call that changes what you approved (hooks, MCP servers, trusted folders, browsers signed in to the browser UI): it is decided as if the hook had said nothing. Nor does an allow rule ([What only you can do](#what-only-you-can-do)).
- A `PermissionRequest` hook that allows (`"decision": {"behavior": "allow"}`) can send with it, beside `behavior`:
  - `updatedInput`, the arguments with which the call runs instead. The new call passes your deny and ask rules, plan mode
    and the checks of critical commands again; the hook is not asked a second time. You see the old and the new call.
  - `updatedPermissions`, a list of changes, one of which can be the hook's `permission_suggestions` as they came.
    `addRules`, `removeRules` and `replaceRules` change the rules for one `behavior` (`allow`, `ask`, `deny`): with
    `"destination": "session"` for this conversation, its subagents too (`deny` and `ask` stay with it over a restart of the daemon; `allow` ends with the daemon, or when the conversation goes on in another folder); with `localSettings` or
    `userSettings` in your own settings, where they stay. `setMode` changes the permission mode of this conversation.
    A line says what was changed, and what was not. A hook cannot write `projectSettings`, turn on bypass mode, take a `deny` or
    `ask` rule out of a file, replace the rules of a file, allow approvals of hooks or commands outside the sandbox, or add folders (`/add-dir`
    does). Nothing is changed when another hook refuses.
- `"permissionDecision": "defer"` (`PreToolUse`) puts a call off, for a program that runs `onlybash -p` and asks its own user. The call is not
  made. The run ends with exit code 0, and its JSON result has `"stop_reason": "tool_deferred"` and `deferred_tool_use` (`id`, `name`, `input`).
  `onlybash -p --resume ID` without a prompt runs the hook for this call again: `allow`, with `updatedInput` for example, makes the call and the agent goes on;
  `deny` tells the agent; `defer` waits further. A prompt drops the call: the agent answers it and knows that the call was not made. Of several
  calls that hooks put off in one answer the first one waits, and the agent is told to make the others again. When the tool is
  gone at the resume, the run fails with `"stop_reason": "tool_deferred_unavailable"` and the call goes on waiting. `deny` wins over `defer`, `defer` over
  `ask`. In the terminal, in a subagent and in a scheduled run `defer` does nothing but a line that says so. The permission mode is not kept: give
  `--permission-mode` again.
- `sessionTitle` (`UserPromptSubmit`, `SessionStart`) names the conversation. `suppressOriginalPrompt` is taken and changes
  nothing: the message about a prompt that a hook blocked never repeats the prompt.
- <a id="hooks-on-edit-and-write"></a>**Hooks on `Edit` and `Write`**, such as `"matcher": "Edit|Write"` with a formatter, hear of the files that a
  command changed, although the model changes them with bash. After the command a `PostToolUse` hook runs once for each
  file, up to 50, with `tool_name` `Write` for a new file and `Edit` for any other, `tool_input.file_path`, and
  `tool_response` with `filePath`, `type` and, for up to five files, `structuredPatch`. What it says reaches the model with the file's name. It hears of no file that Git
  ignores, that was removed, that `git checkout` and the like put in place, or where there are no
  [file snapshots](#file-snapshots). A `PreToolUse` hook is asked before the command about each file that the
  command names as one it writes (`> .env`, `sed -i`, `cp`): it can refuse the command or have you asked, and its
  `allow` does nothing. What a script changes nobody knows before. There is no `content`, `old_string` or
  `new_string`. A hook whose matcher takes `Bash` too runs for the command only.
- `PostToolUse` of a command that changed files gets `bashEditDiff` in `tool_response`, when
  [that is on](tui.md#what-a-command-changed): `changedFiles` (full paths, at most 200), `createdFiles`,
  `deletedFiles`, `files` (at most five, with `filePath` and `hunks`), `moreFiles`, and `shared`, `skipped` or
  `unavailable` when they are `true`. Use it to find what to look at, not to enforce something.
- `"retry": true` (`PermissionDenied`) tells the model that it may try the call
  again. It is checked again, and nothing is allowed by it.

- `PostToolBatch` gets `tool_calls`: `tool_name`, `tool_input`, `tool_use_id` and, as
  text, the `tool_response` that the model reads. `"continue": false` ends the turn, too.
- `PreSkillShellCommand` comes after the rules, in bypass mode too, and only for commands that would run. It gets the input of `PreToolUse`
  (`tool_name` is `Bash`) and `command_name`, `command_source` (`userSettings`, `projectSettings`, `plugin`) and
  `invoked_by`: `user`, `claude`, or `other`, such as an agent's `skills`. It can only refuse: `allow` changes nothing, and `ask`, `defer` and
  `updatedInput` refuse, too. `hookEventName` may be `PreToolUse`, so one script serves both events. `"continue": false` stops the skill before
  its first command. A `prompt` or `agent` hook cannot run here and refuses each command it matches. When a hook fails, the command runs unless it has `"onFailure": "block"`; a
  line in the terminal says `Ran anyway in /NAME`, as `Not run in /NAME` does for one that was refused.
- `PreModelSwitch` answers as `PreToolUse` does, with `permissionDecision` `deny`, `ask`
  (you confirm it in the terminal; any other client is refused) or `allow`. It has 30
  seconds; without an answer by then the model stays. Both events get `from_model`,
  `to_model`, `requested_model`, `source`, `context_tokens`, `prompt_cache_warm`,
  `cache_ttl`, `estimated_cache_write_usd` (an estimate) and `pricing`. They run for a conversation
  that had a turn. A fallback model for one turn is no switch. `allow` skips
  OnlyBash's own question about the cache; where a hook asks, only its question comes.
- `TaskCreated` and `TaskCompleted` get `task_id`, `task_subject`, `task_description` and
  `teammate_name`. They do not run for the to-do list of a single agent. When a teammate is
  about to stop, `TaskCompleted` runs for each task it has in progress. A hook that blocks
  keeps it working, within the limits of `Stop`; `{"continue": false, "stopReason": "…"}`
  lets it go idle, also when another hook blocks. The task stays in progress either way.
- `TeammateIdle` gets `teammate_name` and `team_name`, which `TaskCreated` and `TaskCompleted` have too, runs after `SubagentStop`, and answers in the
  same way, within the same limits.
- `DirectoryAdded` gets `directory` and `source`, which is `slash_command`. The agent reads the
  `systemMessage` of the hooks and how many failed, and answers at once if it is idle; why one failed
  is in the daemon's log. It does not run before the first prompt of a conversation, for `--add-dir`,
  for a folder added in `/permissions`, or for one inside a folder that is there already.
- `Elicitation` gets `mcp_server_name`, `message`, `mode` (`form` or `url`), `requested_schema` or `url`,
  and `elicitation_id`. With `"action"` it answers for you: `accept` with the values in `content`,
  `decline` or `cancel`. This works in `-p` and in the background too, where nobody can be asked. A
  link that a hook accepts is not opened. Without an `action` you are asked.
- `ElicitationResult` gets your `action` and `content`. An `action` of the hook takes the place of
  yours, and `content` replaces all your values. A decline of one hook beats the others. The values
  go to the server as the hook wrote them, and you do not see why a hook declined. The matcher of both events is the name of the server.
- `terminalSequence`, a field beside `hookSpecificOutput`, is written to your terminal: a bell, a window
  title (OSC 0, 1, 2) or a notification (OSC 9, 99, 777), one or more, each ended with BEL or ST:

  ```bash
  printf '%s' '{"terminalSequence":"\u001b]777;notify;OnlyBash;Needs your attention\u0007"}'
  ```

  Anything else in it, such as a colour, a link, the clipboard or a character you cannot see, and all of it is dropped
  and named in `ignored_fields`. Also dropped are commands that share a number: of OSC 9 only text and
  the progress bar (`9;4`) pass, of OSC 777 only `notify`, of OSC 99 no question and no report. The whole is at most 4,096 bytes. It works
  for hooks of a turn and for `Notification`, in the terminal that shows the conversation; not for async hooks, `SessionEnd`,
  subagents or `-p`. In tmux it needs `set -g allow-passthrough on`.

**Files and settings.** From the first prompt to the end of the session OnlyBash looks
at these files once a second (at skills and agents every five seconds), whatever changed them:

- `FileChanged`: the matcher is also the list of files, such as `.envrc|.env`: names in the
  working folder, no patterns. A hook can name more with `watchPaths` (full paths), here or in
  `SessionStart` and `CwdChanged`; each such answer replaces the last one. A group without a matcher runs for
  all of them. The hook gets `file_path` and `event`: `change`, `add` or `unlink`.
  **A hook that writes the file it watches runs again after each write**, as in Claude
  Code. Have it write only when there is something to change, or it runs once a second
  until the session ends: `grep -q $'\r$' "$f" && sed -i 's/\r$//' "$f"`, not `sed` alone.
- `CwdChanged` gets `old_cwd` and `new_cwd`, and runs with the hooks of the new folder. It has no matcher.
- `ConfigChange`: the matcher is tested against `source`: `user_settings`,
  `project_settings`, `local_settings`, `policy_settings` or `skills` (skills, commands and
  agents). A hook that blocks does not keep the old settings here: you are told during a turn,
  and the change counts from the next turn.

**Worktrees.** With an approved `WorktreeCreate` hook OnlyBash does not make worktrees with
git: the hook does, for `--worktree`, subagents and background sessions. It gets the
`name` and prints the folder as its last line; an HTTP hook answers with `worktreePath`.
If it fails or names no folder, nothing starts. A full path with `.` or `..` in it and a
link inside the repository are refused, and so is a folder in which git would work on
your main checkout. When the agent leaves such a worktree and is to remove it
([`exit_worktree`](reference.md#worktrees)), you are asked first, and then the `WorktreeRemove` hook gets its
`worktree_path`. Without such a hook git removes the folder, if it is a git worktree; its
branch stays. The same goes for a folder of `--worktree` when you quit. Those of subagents and background
sessions are not removed.

```jsonc
{ "hooks": { "WorktreeCreate": [ { "hooks": [ { "type": "command",
    "command": "D=\"$HOME/work/$(jq -r .name)\"; svn checkout https://svn.example.com/trunk \"$D\" >&2 && echo \"$D\"" } ] } ] } }
```

**Session and agent events.** The matcher is tested against:

| Event | Matcher values |
| --- | --- |
| `Setup` (`trigger`) | `init` (`-p --init`, `--init-only`); `maintenance` (`-p --maintenance`) |
| `SessionStart` (`source`) | `startup`; `resume` (`--resume`, `--continue`, `/resume`); `clear` (`/clear`); `fork` (`--fork-session`, `/branch`, `--bg` with a copy); `compact` |
| `SessionEnd` (`reason`) | `clear`; `resume` (you went to another conversation with `/resume`); `prompt_input_exit`; `other` (`-p`, a closed terminal, a signal, `onlybash stop`) |
| `PreCompact`, `PostCompact` (`trigger`) | `manual`, `auto` |
| `SubagentStart`, `SubagentStop` (`agent_type`) | the subagent's name |
| `InstructionsLoaded` (`load_reason`) | `session_start`; `include` (a file that another one imports); `nested_traversal` (of a folder below); `path_glob_match` (a rule with `paths`, given as `globs`). The last two have `trigger_file_path` |
| `UserPromptExpansion` (`command_name`) | the command's name without `/` |
| `Interrupt` (`source`) | `user`; `system`, when a hook ended the turn. `reason` is `stop` or `permission_denied`; `via`, where it is known, `terminal` or `client` |
| `PreModelSwitch`, `PostModelSwitch` | the new model's usual name, such as `claude-opus-5` for every spelling of it. For a model that is not a Claude model every hook runs: check `to_model` |
| `Notification` (`notification_type`) | `permission_prompt`: a permission, plan or question is open and no key was pressed for 6 seconds; `idle_prompt`: 60 seconds after the work ended, no key since; `agent_needs_input`, `agent_completed`: another session changed while the agents view is open; `auth_success`, `auth_storage_failure`: a sign-in with `/login` is done, or worked and could not be saved (after the first prompt, as before it no conversation has hooks); `elicitation_dialog`, `elicitation_url_dialog`: an MCP server asks, or wants a page opened (instead of `permission_prompt`); `quota_auto_resume_fired`, `quota_auto_resume_stale`, `quota_auto_resume_disabled`: after a rate limit OnlyBash goes on, waits for Enter because the computer slept, or has stopped going on by itself |
| `StopFailure` (`error`) | `rate_limit`; `authentication_failed` (HTTP 401 or 403, or the ChatGPT session expired); `billing_error`; `invalid_request`, also a conversation that is too long and an answer that a content filter stopped; `max_output_tokens`, an answer cut off at the output limit; `model_not_found`; `server_error`, also an overloaded service or a stream that broke off; `unknown`, such as no connection |

```jsonc
{ "hooks": {
    "SessionStart": [ { "matcher": "startup|clear", "hooks": [ { "type": "command", "command": "git log --oneline -5" } ] } ],
    "Notification": [ { "hooks": [ { "type": "command", "command": "jq -r .message | mail -s OnlyBash me@example.com" } ] } ]
} }
```

- `SessionStart` runs with the first prompt you send, not when the terminal
  opens: a conversation you only look at runs none, and then no `SessionEnd`.
  The prompt waits for the hooks. One can also name the session
  (`sessionTitle`).
- `Setup` is for what is done once, such as installing dependencies in CI. Only
  `command` hooks run on it. To see what they said: `-p --output-format
  stream-json --verbose`.
- `SessionEnd` hooks have 1.5 seconds together. A longer `timeout` on a hook in
  a settings file raises that, up to 60 seconds;
  `ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS` sets it. When you quit while a turn
  works, it goes on in the background and the hooks run after it. `/background`
  ends nothing. The hooks do not run when the daemon is stopped or killed first.
- `StopFailure` runs after the retries and the fallback models, before the
  error is shown, and gets it as `error`, `error_details` (the HTTP status, if
  there was one) and `last_assistant_message` (the text you see). What the hook
  prints and its exit code count for nothing. Only `|` divides a list in its
  matcher. It runs for the main agent, not for a subagent, and not when you
  stop the turn or a budget ends it.
- `Notification` hooks do not depend on `preferredNotifChannel`.
- A session hook that fails, prints to stderr with an error, or takes too long
  is reported with its reason (not `Notification`, `StopFailure`, `PostCompact`, `InstructionsLoaded` and `Interrupt`), and the session goes on.
- With `-p`, a hook of the managed settings that could not be started, took too long or printed JSON that cannot be used
  while the run goes on is named in a warning on stderr, as in Claude Code.
- A file approved before OnlyBash ran these events or a type of hook keeps its
  other hooks; the new ones wait until you approve it again.

**In skills and agent files.** The header of a `SKILL.md`, a command file or an
[agent file](agents.md) can have the same `hooks` block, in YAML:

```yaml
---
name: secure-operations
description: Perform operations with security checks
hooks:
  PreToolUse:
    - matcher: "Bash"
      hooks:
        - type: command
          command: '"${CLAUDE_PROJECT_DIR}"/scripts/security-check.sh'
---
```

* A skill's hooks run from the moment you or the model use it to the end of the
  conversation (quit, `/clear`, `/resume`), in its subagents too. A restart of the
  daemon does not end them, and a copy of the conversation (`/branch`, `/fork`,
  `--fork-session`) goes on with them. `"once": true` ends
  one after its first run that succeeds; one that fails or blocks stays.
* An agent's run while that agent runs, not in agents it starts. Its `Stop` hook
  counts as `SubagentStop`.
* Each file needs your approval, in `/hooks` or with `onlybash hooks approve --file
  .claude/skills/NAME/SKILL.md`. A project's file also needs a repository you trust
  (`onlybash trust`); outside git its hooks do not run. Until then the skill or agent works without
  them, and you are told when it is used.
* A header that cannot be read runs nothing, and `/hooks` says which line. YAML anchors and
  tags are not read. `hooks` of a plugin's skill or agent and of `--agents` have no
  effect.

**Plugins.** An installed plugin's hooks are approved with the plugin and listed
here as `plugin NAME`. A project's settings cannot switch them off
([plugins.md](plugins.md#hooks)).

**Permissions.** Deny beats ask beats allow, across hooks and rules. A hook's
allow is an allow rule for that one call: a deny or ask rule still wins, and so
does [plan mode](#plan-mode) for edits and for commands that are known to change something. A hook's deny holds in bypass mode, where its ask does nothing. Arguments a hook rewrites
(`updatedInput`) pass every check again. Calls with a hook run one at a time.

**Running.** Hooks run on your machine, outside any sandbox, in the run's
folder, with `PATH`, `HOME`, `USER`, `SHELL`, `LANG`, `LC_*`, `TMPDIR` and the
project folder as `CLAUDE_PROJECT_DIR` and `ONLYBASH_PROJECT_DIR`; provider
keys are not passed. Input is Claude Code's JSON on stdin, with its tool names:
a picture opened with `view_image` is `Read` with `file_path`, so a `Read`
matcher guards it (the matcher `view_image` works too).

**How a command ends.** Use either the exit code or JSON. When a hook does both:

| It ends with | and prints a JSON object that can be used | and prints something else, or nothing |
| --- | --- | --- |
| 0 | the fields count | it goes ahead |
| 2 | it blocks, whatever the fields allow. The reason is the JSON's, if that blocks too; other fields count as well | it blocks, with stderr as the reason |
| any other code | the fields count, as with 0, but for a hook with `"onFailure": "block"`: that one failed | a warning, and the action goes ahead, unless the hook has `"onFailure": "block"` |

Running out of time is such a failure too, whatever was printed. `"onFailure": "continue"` says what holds without it. `onFailure` has no effect on `Stop`, `SubagentStop`,
`TaskCompleted` and `TeammateIdle`, and a failed `WorktreeCreate` or `WorktreeRemove` hook always stops
the action. On those first four events exit code 2 does not block when nothing is on stdout and stderr has
`No such file` or `can't open`: the script is missing, and the agent cannot repair that. For an
`Elicitation` an `action` counts with exit code 0 only.

**Variables for later commands.** Command hooks of `SessionStart`, `Setup`, `CwdChanged` and `FileChanged` get
the path of a file as `CLAUDE_ENV_FILE`. The shell code they append to it runs before each later
command of the conversation, its subagents' too, also after a restart and `--resume`:

```bash
echo 'export NODE_ENV=production' >> "$CLAUDE_ENV_FILE"
direnv export bash >> "$CLAUDE_ENV_FILE"
```

`declare -x` and `$'…'`, as bash and direnv print them, work with any `/bin/sh`. What several hooks write runs in the order `Setup`, `SessionStart`, `CwdChanged`, `FileChanged`, and as they are configured. A hook that runs
again replaces what it wrote before (for `FileChanged`: about the same file), and what a hook wrote
counts only while it is approved. `/cd` ends what `CwdChanged` and `FileChanged` hooks wrote. The code cannot change `HOME`, the folder a command starts in, or
where OnlyBash keeps its files; a line under the prompt names such a variable the first time. Over 64 KiB together, the rest is left out. PowerShell hooks get no such file.
A command that names a file, such as `cat .envrc`, is approved with what the file holds, so it stops running when
the file changes; `direnv export bash >> "$CLAUDE_ENV_FILE"` names none.

**Starting a conversation.** A `SessionStart` hook that installs skills returns
`"reloadSkills": true`: they are read again before the first prompt. In `-p`, `"initialUserMessage"` is the first user message. Your own prompt, if there is one,
follows once it is answered, and the output is the last answer. With such a hook approved, `-p`
needs no prompt.

**PowerShell.** `"shell": "powershell"` has PowerShell read the command: `pwsh`, or
`powershell.exe` where Windows has no other. It starts without your profile, and with the
execution policy `Bypass` for this process. Name a script as
`"& \"$env:CLAUDE_PROJECT_DIR\\hooks\\check.ps1\""`; `${CLAUDE_PROJECT_DIR}` works too, and
`$CLAUDE_PROJECT_DIR` is empty there. Without PowerShell the hook is listed as unsupported.

**Different from Claude Code:** the approval, in `-p` too; `PermissionRequest`
cannot allow what an ask rule sends to you; matchers are RE2 (no lookaround);
the environment above; `enableHooks`; redirects of an HTTP hook, and a project's
`allowedHttpHookUrls`; a
`prompt` or `agent` hook without `model` asks the conversation's model, not a small one. Refer to scripts with
`$CLAUDE_PROJECT_DIR`: a relative path is looked up in the run's folder, which
is another one in a worktree. Other events and hook types than those above are
listed as unsupported, and so are not run. `CwdChanged` is about `/cd` only, because every command
starts in the project's folder. `InstructionsLoaded` does
not run after a compaction. `context_window`
has no figures about use. `StopFailure` never has the errors
`oauth_org_not_allowed`, `account_on_hold` and `cloud_credential_error`:
OnlyBash does not tell them apart.

## Skills and MCP servers

`mcpServers`, `enabledMcpjsonServers`, `disabledMcpjsonServers` and
`enableAllProjectMcpServers` use Claude Code's names and format. The approval
keys are ignored in a project's shared `.onlybash/settings.json`, so a
repository cannot approve its own servers. `onlybash mcp …` edits them for
you; `MCP_TIMEOUT` (ms) bounds a server's start-up. Skills need no settings:
see [skills-and-mcp.md](skills-and-mcp.md).

## Environment variables

Environment variables beat every settings file. OnlyBash reads Claude Code's
variables wherever it has the feature: names without a product prefix are
the same (`ANTHROPIC_BASE_URL`, `API_TIMEOUT_MS`, `BASH_MAX_TIMEOUT_MS`,
`MCP_TOOL_TIMEOUT`, `DISABLE_AUTO_COMPACT`, `HTTPS_PROXY` …), and
`CLAUDE_CODE_X` / `CLAUDE_X` are read as `ONLYBASH_X`
(`ONLYBASH_MAX_RETRIES`, `ONLYBASH_SHELL_PREFIX`, `ONLYBASH_CONFIG_DIR` …).
The `CLAUDE_CODE_*` names themselves are not read, because Claude Code
exports some of them to the commands it runs.

### What commands see of your environment

As in Claude Code, the agent's commands inherit the environment: your home
folder (`~`), name, language, `GOPATH`, proxies, ssh agent and so on. So `git
commit` finds `~/.gitconfig` and `go build` its cache. Always taken out is what
Claude Code takes out when `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` is set:

* what OnlyBash was given: the variables in `apiKeyEnv` and `tokenEnv`, all of
  `ONLYBASH_*` and `CLAUDE_CODE_*`, and another variable with the same value;
* names that look like a credential (`…_KEY`, `…_TOKEN`, `…SECRET`,
  `…PASSWORD`, `…AUTH`, `…CREDENTIALS`, `…HEADERS`) and values that do
  (`postgres://me:pw@db`, `sk-…`, a private key). `PIP_INDEX_URL` and
  `NPM_CONFIG_REGISTRY` lose only the password. **`GITHUB_TOKEN`, `GH_TOKEN` and
  the proxies' passwords stay**, as in Claude Code, unless `apiKeyEnv` names them;
* `OTEL_*`, also for MCP servers, the status line and `!` commands ([monitoring.md](monitoring.md)); what changes how a shell reads a command (`CDPATH`, `BASH_ENV`,
  `SHELLOPTS`, exported functions); `GIT_DIR` and the like.

A secret that looks like none stays. An agent's `allowed_env` (API) hands
over a variable by name.

| What runs | Environment |
| --- | --- |
| `bash` tool, in the background too, in subagents and for skills | as above |
| the same in the [sandbox](#command-sandbox) | as above; `~` can be read, not written |
| `docker` executor | the image's own; of yours only what `allowed_env` names and the call sets |
| [hooks](#hooks) | the short list there |
| MCP servers | as in Claude Code, all of the environment, **with keys**, and the server's `env`; with `ONLYBASH_MCP_ALLOWLIST_ENV=1` only `PATH`, `HOME`, the language and the like beside that `env` |
| `!` commands you type | your terminal's, whole |

The environment is that of the terminal which started the background service;
`onlybash restart` takes over the current one.

[env-vars.md](env-vars.md) lists every variable OnlyBash reads and maps
each of Claude Code's to its counterpart or says why there is none; it is
generated from `internal/envvar`. `onlybash config env` shows the same in
the terminal, with the values that are set.

## Code layout

Each feature is a module with a thin controller over a service that owns its
model:

| Module | Controller | Service and model |
| --- | --- | --- |
| Settings and providers | `cmd/onlybash/cli_config.go` | `internal/config` (`settings.go`, `providers.go`, `claudecode.go`, `init.go`, `defaults/providers.json`, `defaults/settings-init.json`) |
| Environment variables | `cmd/onlybash/cli_config.go` (`config env`) | `internal/envvar` (registry, generated `docs/env-vars.md`) |
| Permission rules | (none) | `internal/runtime/permission_rules.go`, `permissions.go` |
| Credentials and ChatGPT OAuth | `cmd/onlybash/cli_auth.go` | `internal/auth` |
| Daemon | `cmd/onlybash/cli_lifecycle.go`, `server.go --daemon` | `internal/daemon` |
| Self-update | `cmd/onlybash/cli_lifecycle.go` | `internal/update` |
| Model catalog | `internal/api/routes_models.go` | `internal/server/models.go` |
| Wire protocols | (none) | `internal/model` (`openai.go`, `anthropic.go`, `codex.go`) |

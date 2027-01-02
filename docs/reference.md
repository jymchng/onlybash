# Reference: every command and every tool

One page listing everything OnlyBash offers: the `onlybash` CLI, the
conversation flags, the TUI's slash commands and keys, and the tools the agent
can call. Each row links to the guide that explains it. `onlybash <command>
--help` prints a command's own usage.

## CLI

| Command | What it does | Guide |
|---|---|---|
| `onlybash [options] [prompt]` | Open the terminal UI; a prompt starts the conversation | [tui.md](tui.md) |
| `onlybash -p [prompt]` | Print the response and exit; piped stdin is added to the prompt (at most 10 MB; if nothing arrives in 3 s, a warning is printed and the prompt runs without it, as in Claude Code) | [README](../README.md#quick-start) |
| `onlybash --bg [-n name] [prompt]` | Start a session in the background | [tui.md](tui.md) |
| `onlybash --goal-max "<intent>" [-p\|--bg]` | Start a goal-max run: in the TUI, to the end without it (`-p`), or in the background (`--bg`) | [tui.md](tui.md#goal-max-goal-max) |
| `onlybash goal-max list\|show\|goals\|pause\|resume\|cancel\|add\|skip\|postpone\|delete\|first\|check\|logs` | Goal-max runs without the TUI (`goal-flow` too); below | [tui.md](tui.md#goal-max-goal-max) |
| `onlybash --continue` / `-c` | Continue the latest conversation in this folder | [tui.md](tui.md) |
| `onlybash --resume [session]` / `-r` | Pick a conversation, or resume one by id or title, also one of another worktree of the repository | [tui.md](tui.md) |
| `onlybash attach ID\|NAME` | Open a session by id or part of its name, from any folder; Ctrl+Z detaches | [tui.md](tui.md) |
| `onlybash agents [--json]` | The agents hub, or the session list as JSON | [tui.md](tui.md) |
| `onlybash chat` | The terminal client with explicit flags (below) | [tui.md](tui.md) |
| `onlybash run` | Run one task and print its result; `--verbose` shows a running command's new output lines on stderr (not with `--json`) | [api.md](api.md) |
| `onlybash server` | Run the Agent API server in the foreground | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash agent create\|list\|get\|delete` | Manage agents | [api.md](api.md) |
| `onlybash task submit\|get\|list\|watch\|cancel\|result` | Manage tasks | [api.md](api.md) |
| `onlybash session create\|list\|get\|close\|transcript` | Manage sessions | [api.md](api.md) |
| `onlybash session export [--all] [--force] ID\|NAME [FILE]` | Save a stored conversation: Markdown in a `.md` file, else plain text; on stdout without a file. Long tool inputs and results are shortened unless `--all`; a file that is there is kept unless `--force` | [tui.md](tui.md#exporting-a-conversation) |
| `onlybash login [--no-browser]`, `logout` | Sign in to your OnlyBash account with Google or GitHub, and out | [account.md](account.md) |
| `onlybash setup-token [--no-browser]` | Print a login token for scripts and CI, for `ONLYBASH_LOGIN_TOKEN` | [account.md](account.md) |
| `onlybash auth`, `auth status [--text]`, `auth login PROVIDER`, `auth logout PROVIDER` | Credentials of model providers; `login codex` signs in with OAuth | [configuration.md](configuration.md) |
| `onlybash config`, `config init\|providers\|add-provider\|get\|set\|unset\|check\|env\|path` | Settings, the starter file, providers and environment variables; `check` validates every file | [configuration.md](configuration.md#editing-from-the-command-line) |
| `onlybash sandbox [--mode M] -- CMD…` | Run one command as an agent's command runs in the command sandbox; returns its exit code | [configuration.md](configuration.md#command-sandbox) |
| `onlybash mcp list\|get\|add\|add-json\|add-from-claude-desktop\|serve\|remove\|approve\|deny\|login\|logout` | MCP servers, as `claude mcp` | [skills-and-mcp.md](skills-and-mcp.md) |
| `onlybash plugin list\|install\|uninstall\|configure\|enable\|disable\|update\|validate`, `plugin marketplace list\|add\|update\|remove` | Plugins and marketplaces, as `claude plugin` | [plugins.md](plugins.md) |
| `onlybash trust [--hash HASH\|--revoke] [FOLDER]` | Say whether you trust a git repository, or outside git a folder's own `settings.local.json`, and whether its instruction files may import files from outside | [configuration.md](configuration.md#trusting-a-folder) |
| `onlybash auto-mode defaults\|config\|critique\|reset` | The rules that auto mode goes by, as JSON: the built-in ones, or those that count with yours (`--label PREFIX`: only those that begin so). `critique` asks the model what is wrong with yours, `reset` removes them (`--yes`: without a question) | [configuration.md](configuration.md#auto-mode) |
| `onlybash hooks list\|approve\|deny\|revoke` | Command hooks of this folder and your decision about them | [configuration.md](configuration.md#hooks) |
| `onlybash skills`, `skills path` | Skills, [what is wrong with one](skills-and-mcp.md#a-skill-that-does-not-show-up), and where they are found | [skills-and-mcp.md](skills-and-mcp.md) |
| `onlybash schedule add\|list\|show\|pause\|resume\|run\|rm` | Prompts that start at a time (`--at`) or repeatedly (`--every 2h`, `--daily 09:00`, `--weekly "mon,wed 09:00"`), in a new session of a folder or in `--session ID`. `add` shows the schedule and asks to confirm, so it needs a terminal. Nobody is there to answer: what needs approval is refused, and `bypassPermissions` applies only when `--permission-mode` names it. Missed slots become one run, three failures in a row pause it (not those of a provider that is down or limits the rate), and repeating schedules expire after 30 days unless `--expires DATE\|never`. **After a reboot or `onlybash stop`, nothing runs until OnlyBash is next used** | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash cleanup --dry-run [--json]` | List the old conversations that `cleanupPeriodDays` will delete; it deletes nothing itself | [configuration.md](configuration.md#deleting-old-conversations) |
| `onlybash purge [PATH\|--all] [--dry-run] [-y\|--yes] [-i\|--interactive] [--json]` | Delete what OnlyBash keeps about one project on this computer, or with `--all` about every one; without a folder you pick one; lists it and asks first | [configuration.md](configuration.md#deleting-what-is-kept-about-a-project) |
| `onlybash import [claude\|codex\|gemini\|cursor] [--dry-run] [-y\|--yes]` | Bring over settings, instructions, MCP servers, commands, agents and skills of Claude Code, Codex, Gemini CLI and Cursor; lists them and asks first | [skills-and-mcp.md](skills-and-mcp.md#importing-from-claude-code-codex-gemini-cli-and-cursor) |
| `onlybash usage [--days N \| --all] [--project DIR] [--json]` | What was spent in the last N days (7), or since the first: tokens and estimated cost per day, project and model of each provider, and the conversations that cost most | [configuration.md](configuration.md#what-was-spent) |
| `onlybash web [--addr HOST:PORT] [--cert FILE --key FILE \| --behind-proxy https://NAME]`, `web link`, `web devices [revoke ID\|all]` | Read and answer your conversations in a browser or on a phone, while it runs; `link` prints an address for one more device | [web.md](web.md) |
| `onlybash msg [--wait] [--from NAME] SESSION [message]`, `msg --status SESSION` | Write to a session by id, name, `host:name` or `uds:` address (message from stdin when left out); `--wait` prints the answer | [control-socket.md](control-socket.md) |
| `onlybash sockets` | Sessions with their control sockets | [control-socket.md](control-socket.md) |
| `onlybash remote list\|test\|login\|add` | Other OnlyBash servers: name, check and sign in. `attach`, `logs`, `stop`, `rm` and `msg` take `HOST:NAME` for a session there | [configuration.md](configuration.md#remote-hosts) |
| `onlybash daemon new-state` | Put a damaged list of conversations aside, for an empty one, if it cannot be rebuilt (`daemon ensure` and `daemon key` are for SSH hosts) | [configuration.md](configuration.md#the-per-user-daemon) |
| `onlybash daemon status\|stop\|logs` | The same as `onlybash status`, `stop` and `logs`; `daemon status` ends with exit code 1 when no daemon runs | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash status` / `restart` | The per-user daemon: state, [what runs and waits](OPERATIONS.md#what-it-does-right-now), or restart with a new binary or settings | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash stop [ID]` | Stop a session's work, or the daemon with no id | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash respawn ID\|--all` | Restart a session, running or stopped, from its saved conversation; `--all`: every one that is working | [tui.md](tui.md#standalone-agent-hub) |
| `onlybash kill ID` | Stop a session and keep its conversation | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash doctor` | Check the installation: version, settings files (each parsed), agent files and [skills](skills-and-mcp.md#a-skill-that-does-not-show-up) that cannot be used, daemon, [browser UI](web.md) (whether it runs and from where it can be reached), the provider in use (asks it for its models with your key, so a wrong key, address, proxy or certificate shows; credit and limits do not), variables of MCP servers that are not set or held back; exits 1 when it finds issues | — |
| `onlybash rm ID\|NAME` | Take a finished background session off the `agents` list; the conversation is kept for `--resume`. A session still working is refused | — |
| `onlybash logs [ID\|NAME]` | A session's recent conversation (by id or part of its name), or the daemon log with no session | [OPERATIONS.md](OPERATIONS.md) |
| `onlybash update [--check] [--force]` | Install the latest release; `--force` also when you have it | [README](../README.md) |
| `onlybash changelog [--since VERSION\|--all] [--brief] [VERSION]`, also `release-notes` | What changed since the version you updated from, newest first; part of the program, so it needs no network | [configuration.md](configuration.md#updating) |
| `onlybash version`, `help` | Build information, usage | |
| `onlybash completion bash\|zsh\|fish\|powershell` | Print a shell completion script: `source <(onlybash completion bash)` in `~/.bashrc`, `source <(onlybash completion zsh)` in `~/.zshrc`, `onlybash completion fish > ~/.config/fish/completions/onlybash.fish`, or `onlybash completion powershell \| Out-String \| Invoke-Expression` in `$PROFILE`. It completes commands, subcommands, flags, permission modes, providers and models from the settings, configured MCP server names, and the ids of sessions and goal-max runs in a daemon that is already running (never starting one). `install.sh` prints the line for your shell | — |

An unknown command or subcommand that is close to a known one is answered
with `did you mean "list"?` (exit 2). A prompt of at most three words whose
first word is one edit from a command (two for words of seven letters or
more), such as `onlybash statsu`, asks `Run it? [Y/n/p=send as prompt]` on a
terminal and exits 2 with the suggestion elsewhere; quote a sentence, or
write more words, to send it as a prompt.

Global flags: `--server URL`, `--token TOKEN`, `--json`.

### Goal-max without the TUI

`onlybash --goal-max "<intent>"` (or `--goal-flow`) starts a goal-max run.
`--goal-max-goals FILE` starts from a goal list (one goal per line, blank
lines and `#` comments skipped; or a Markdown task list, below) at implement; `--skip-clarify` starts at
decide goals. A prompt argument beside `--goal-max` is a usage error.

- In the TUI (no `-p`/`--bg`): the run starts as the terminal opens.
- `-p`: runs to the end with nobody to ask. Phases are not offered
  `ask_user_question` and record their assumptions; a give-up question is
  answered "Stop", so the run fails. Text output prints progress lines on
  stderr and the summary on stdout; `--output-format json` prints one
  `{"type":"result","subtype":"goal_flow","is_error","workflow_run_id","session_id","state","reason","summary","files_affected","goals":[{"goal_id","text","status","attempts"}],"usage","duration_ms"}`
  (the tokens in `usage` are those of the phases' own replies; `cost_usd` has their
  subagents too, and is `null` when a phase's model has no price);
  background shells still running are reported as with plain `-p`
  (`background_shells`, or one line on stderr);
  `stream-json` prints every run event as `{"type":"system","subtype":"workflow","event":…}`
  and the result last. With `--verbose`, text output also shows on stderr the
  new output lines of running commands, as plain `-p --verbose` does, each
  with the phase and goal it belongs to, and the subagent if one runs it:
  `⎿ [implement 2/5 · run tests] ok ./api`. When several commands of one
  agent run at once the command is named too (`#2 go test ./…`). While
  several print, each prints at most every 2 seconds, its newest lines, and
  `…` stands for lines left out. The output of goal checks is not shown.
  When the connection to the daemon is lost, a line on stderr says so (in
  every format); it is retried for 30 seconds and the run is followed from
  where it was. Exit 0 completed, 1 failed or cancelled, 130 on
  ctrl+c (the run is cancelled). With `--no-session-persistence` the session
  is deleted before the command returns, however the run ended: its phases,
  transcript, goal list and background shells go with it, so `goal-max show`
  no longer finds the run, and no shells are reported. Such a run cannot be
  paused, only cancelled.
- `--bg`: starts the run in a background session and prints its id, the run
  id and `onlybash attach <id>` (`--json`: `{"session_id","workflow_run_id"}`).

| Command | Does |
|---|---|
| `onlybash goal-max list [--session ID] [--state running,paused] [--json]` | Every session's runs, newest first |
| `onlybash goal-max show RUN_ID [--json]` | The run, its summary, goal list and receipts |
| `onlybash goal-max goals RUN_ID` | The goal list, numbered |
| `onlybash goal-max pause\|resume\|cancel RUN_ID` | Steer the run |
| `onlybash goal-max add RUN_ID [--at N] TEXT` | Add a goal, at position N |
| `onlybash goal-max skip\|postpone\|delete\|first RUN_ID N [--reason TEXT]` | Change goal N; `first` brings it forward |
| `onlybash goal-max check RUN_ID N [--timeout SECONDS] -- COMMAND` | Goal N is verified only if COMMAND exits 0; `check RUN_ID N --clear` removes the check |
| `onlybash goal-max logs RUN_ID [-f]` | The run's events; `-f` follows until it ends |

**Checks.** `goal-max check wfr_… 3 -- go test ./internal/api` says what
"done" means for goal 3 in a form OnlyBash can test. One argument after `--`
is the command as it is (`-- 'make && make test'`); several are quoted and
joined. The model cannot change or remove it with its goal tools, and its
"satisfied" does not count: exit 0 verifies the goal, any other exit code
sends it back to implementing with the end of the output. A command that
cannot be run (exit 126 or 127, a timeout, a refused permission) gives no
verdict. After 5 failures in a row (`goalFlow.maxPhaseAttempts`), or 3 times
not run, you are asked what to do; correct the check first if it is wrong.

- A check has the power of a `bash` command in the session: the same rules,
  permission mode, prompts and sandbox. With nobody to answer a prompt it is
  refused, so allow it with a rule for `-p` runs.
- It may run more than once (a daemon restart, a resumed run), so it should
  be safe to repeat.
- It proves that the command passes, not that the goal is right: the agent
  can edit the tests the command runs, and it can skip or delete the goal
  (the receipt then says `had_person_check`).
- In auto mode the agent's own `goal-max check` commands are refused. An
  agent whose shell can reach the daemon in bypass mode is not held back by
  this; use a sandbox without that access when it matters.
- An older OnlyBash ignores checks and drops them when it next saves the run.

**Markdown task lists.** A `--goal-max-goals` file with a line such as
`- [ ] text` outside a code fence is read as a task list: each open item is a
goal, finished items (`- [x]`) are skipped, open items and text indented
under an open item join its goal, and an open item under a finished one is
its own goal. An item ending in ``(check: `make test`)`` has that check.
Headings, prose and code fences are ignored. The start prints what was
imported and every check command on stderr. **Read a file from someone else
before you start it:** its commands run without a prompt in auto mode.

`onlybash agents --json` adds `goal_max` (`implement 3/7`, `paused`, `done`)
for a session with a run.

### Conversation flags

Accepted by `onlybash` and `onlybash chat`:

| Flag | Meaning |
|---|---|
| `-p`, `--print` | Print the response and exit. Ctrl+C, `SIGTERM` or a closed terminal (not under `nohup`) stops the turn, its running command, and the subagents and background commands it started; JSON output still ends with a result (`is_error`, `Interrupted`), and the exit code is 128 plus the signal: 130, 143 or 129. A second Ctrl+C does not wait for the daemon, and one ends the run within about 10 seconds when the daemon does not answer. A run that cannot start says why on stderr, and JSON output is then one result with `is_error`; only a wrong flag is on stderr alone. A run with JSON output that nobody reads any more (`\| head -1`, a program that ended) stops too, within a second, also in the middle of a command; on Windows, and when the output cannot be written, at the next line. After `kill -9` the daemon stops the turn a minute later, but not a goal-max run |
| `--input-format text\|stream-json` | With `-p`: `stream-json` reads one user message per stdin line (`{"type":"user","message":{"role":"user","content":…}}`), each a turn of the same session ([what else counts](#what-a-script-sends-to--p)); needs `--output-format stream-json` |
| `--output-format text\|json\|stream-json` | With `-p`: plain text, one Claude Code-style result object, or one JSON event per line (`system`/`init`, `assistant` text and `tool_use`, `user` `tool_result`, `result`; fields: [below](#what-a-script-reads-from--p)); `stream-json` needs `--verbose`. Background shells the run leaves running are named in one line on stderr (text) or in the result's `background_shells: [{id, command}]` (JSON), which is absent when there are none. On a terminal, control sequences other than colours are left out; a pipe or file gets the text unchanged |
| `--verbose` | Start with the tool calls unfolded, whatever `viewMode` says. With `-p` and text output: a running command's new output lines on stderr, as they arrive (stdout is unchanged); with `--goal-max` each line names its goal or phase. Required by `stream-json`; changes nothing in `json` |
| `-c`, `--continue` / `-r`, `--resume` | Continue or resume a conversation |
| `--bg`, `--background`; `-n`, `--name` | Start in the background; name the session |
| `--goal-max`, `--goal-flow` INTENT; `--goal-max-goals FILE`; `--skip-clarify` | Start a goal-max run (above) |
| `--provider`, `--model` | Choose the provider and model for this conversation; `opus`, `best`, `opusplan` and the like are [short names](configuration.md#short-names-opus-best-opusplan) |
| `--permission-mode` | `auto`, `manual` (`default`), `acceptEdits`, `plan`, `dontAsk`, `bypassPermissions` |
| `--dangerously-skip-permissions` | Start in bypass mode and allow it in the shift+tab cycle. It asks only about what an `ask` rule names and before [dangerous removals](configuration.md#dangerous-removals). The command sandbox, if on, stays on |
| `--allow-dangerously-skip-permissions` | Accepted for Claude Code compatibility; bypass mode is in the cycle by default |
| `--mode` | Autonomy mode: `guided`, `adaptive`, `autonomous` (default) |
| `--max-budget-usd` | Cost limit of a print-mode run: all its messages, subagents and workflows (omitted or `0` = unlimited) |
| `--max-turns N` | With `-p`: the most model turns (omitted = unlimited); a run that hits it ends with `error_max_turns` |
| `--system-prompt TEXT` | Replace OnlyBash's system prompt for this conversation (project instructions and notes still follow) |
| `--append-system-prompt TEXT` | Add text to the end of the system prompt |
| `--system-prompt-file FILE`, `--append-system-prompt-file FILE` | The same from a file. With the text option as well both count: the file, a blank line, the text. A file that cannot be read ends the start |
| `--exclude-dynamic-system-prompt-sections` | Put what belongs to a person, a folder or a computer into the first message instead of the system prompt, so that runs of many people, best with `-p`, send the same one and read it from the provider's cache: the environment (folder, date, session), your instruction files, the auto memory, language and attribution. Tools, the output style and `--append-system-prompt` stay, so runs that should share it need the same ones. A conversation keeps how it began, also with `--resume`; subagents follow it. No effect with `--system-prompt`, `--system-prompt-file` or an agent that has its own prompt |
| `--append-subagent-system-prompt TEXT`, `--append-subagent-system-prompt-file FILE` | With `-p`: add text to the end of every subagent's system prompt, also of those that subagents start, but not of a copy of the conversation. One of the two |
| `--betas LIST` | With `-p`: beta features for the `anthropic-beta` header, separated by commas, behind those of `ANTHROPIC_BETAS`. Only Anthropic-style APIs get them |
| `--agents JSON` | Subagents for this conversation: `{"reviewer": {"description": "…", "prompt": "…", "tools": ["Read"]}}`, with the fields of [agent files](agents.md#from-the-command-line); with `-p` also the path of a JSON file |
| `--autocompact auto\|TOKENS` | The window this conversation is compacted in, which starts 33,000 tokens earlier: `200000`, `200k`, `1m`; a number from 100 to 1000 means thousands. `auto` is 400,000. Turns automatic compaction on and saves nothing. The managed settings and the [environment](configuration.md) go before it; `/autocompact` saves for later conversations and does not change this one |
| `--json-schema SCHEMA` | With `-p`: the result must match this JSON Schema object; the agent delivers it through a `structured_output` tool, JSON output adds `structured_output`. After five answers without the form (`MAX_STRUCTURED_OUTPUT_RETRIES`) the run fails |
| `-d`, `--debug[=FILTER]` | Log every API call (`api`) and streamed event (`events`) to `~/.onlybash/debug/<time>.log`; the path is printed on stderr. `--debug=api` keeps one category, `--debug='!events'` drops one |
| `--debug-file PATH` | Write the debug log to PATH (turns `--debug` on) |
| `--settings FILE\|JSON` | A settings layer for this conversation, over the settings files and under the managed ones: any key of `settings.json`. Other flags win. A key that all conversations share ends the start with a message ([which](configuration.md#settings-for-one-conversation)) |
| `-w`, `--worktree [NAME]` | Work in a git worktree at `.onlybash/worktrees/NAME` on branch `worktree-NAME` (new ones start from the remote's [default branch](#where-a-worktree-starts); one that is there is reused); NAME is generated when left out. `"#123"` or the address of a pull request or GitLab merge request: its head is fetched from `origin`, whatever repository the address names, into the worktree `pr-123`; one that is there is opened as it is. Only in a repository you trust, and nothing asks for a password: load your ssh key first. What you trusted or approved for the project does not count in a `pr-…` worktree: you are asked again, and files of [`.worktreeinclude`](#files-that-git-ignores) are not copied |
| `--mcp-config JSON\|FILE` | MCP servers for this conversation, `{"mcpServers": {…}}` as a JSON string or file (repeatable); they win over same-named configured servers |
| `--strict-mcp-config` | Use only the `--mcp-config` servers |
| `--channels LIST` | MCP servers that may send messages into this conversation: `plugin:NAME@MARKETPLACE` or `server:NAME`, several with spaces between them (repeatable). See Channels in the guide to skills and MCP |
| `--plugin-dir PATH` | Load a plugin from this folder or `.zip` archive for this conversation, without installing it (repeatable). A folder that holds several plugins loads them all |
| `--plugin-url URL` | Fetch a plugin's `.zip` archive from an `https` address for this conversation (repeatable, or several with spaces). You are shown what is in it and asked first; `#sha256=DIGEST` after the address answers for you ([plugins](plugins.md#from-an-address)) |
| `--setting-sources LIST` | Where settings, skills, commands, agents and workflows are read from, with commas: `user`, `project`, `local` (a settings file only); `""` is none of them. The administrator's always count |
| `--permission-prompt-tool TOOL` | An MCP tool (`mcp__server__tool`) answers permission prompts instead of the user: it gets `{"tool_name", "input"}` and returns JSON `{"behavior": "allow"}` or `{"behavior": "deny", "message": …}` |
| `--permission-prompts host\|none` | With `-p`: `host`, given with stream-json input, [asks the program that runs OnlyBash](#questions-to-the-program-and-interrupts); `none` refuses what would ask, tells the model so and goes on; `--permission-prompt-tool` is not asked. For good: [`denyInsteadOfPrompting`](configuration.md#permissions) |
| `--restricted` | A conversation for test harnesses: no commands and no web tools unless `--tools` names them, file tools only in the working folders, only the managed settings and `--settings`, no `bypassPermissions` ([more](configuration.md#restricted-conversations)) |
| `--safe-mode` | Start without what you have added, to find what breaks a session: no instruction files, skills, commands, plugins, hooks, MCP servers, agents, output style, key bindings, status line or auto memory, also not those from other flags. Permissions, provider, model and tools stay, and so do the managed settings with their hooks and status line. `ONLYBASH_SAFE_MODE=1` does the same, except with `--bg` |
| `--bare` | Minimal mode: no skills, project instruction files, auto-memory, configured MCP servers (only `--mcp-config`), hooks, permission rules from settings files except the managed one, or web tools unless `--tools` names them |
| `--require-hooks` | Fail before the first model call if a configured hook would not run |
| `--disable-slash-commands` | No command menu or slash commands (text starting with `/` goes to the model) and no skills |
| `--ax-screen-reader` | Plain, labelled lines of text for a screen reader instead of the full-screen view ([Accessibility](tui.md#accessibility)); nothing changes for `-p` |
| `--effort LEVEL` | Reasoning effort for each turn: `low`, `medium`, `high`, `xhigh`, `max`. Anthropic gets `output_config.effort`; OpenAI-compatible `reasoning_effort` and ChatGPT `reasoning.effort`. [Another word](configuration.md#a-level-of-your-own) is sent as it is. A provider that refuses a level gets the next lower one; `reasoning.efforts` says what it takes, and `[]` never sends one. For this run only; without it the saved level applies ([order](configuration.md#reasoning-effort)) |
| `--tools LIST` | Built-in tools to offer: `""` for none, `default` for all, or names (`Bash,Edit,Read`); MCP tools stay. A name that is no tool is said on stderr |
| `--include-partial-messages` | With `-p --output-format stream-json`: also print text as `stream_event` objects (`message_start`, `content_block_start`, `content_block_delta`, `content_block_stop`, `message_stop`) |
| `--forward-subagent-text` | With `-p --output-format stream-json`: also print what subagents say, and those at every depth, as `assistant` and `user` lines whose `parent_tool_use_id` is the call that started the subagent. Without it these lines have the task and the tool calls of the agent's own subagents. `ONLYBASH_FORWARD_SUBAGENT_TEXT=1` does the same |
| `--include-hook-events` | With `-p --output-format stream-json`: a `hook_started` and a `hook_response` line for every hook of the conversation; those of `SessionStart` and `Setup` come without it |
| `--init`, `--maintenance` | With `-p`: run the [`Setup` hooks](configuration.md#hooks) with this matcher first |
| `--init-only` | Run the `Setup` hooks (matcher `init`) and the `SessionStart` hooks, then exit: no prompt, no model request, no output, and no session is kept |
| `--replay-user-messages` | With stream-json input and output: echo each user line back with `isReplay: true` |
| `--prompt-suggestions` | With `-p --output-format stream-json`: after each result, also print `{"type":"prompt_suggestion","suggestion":"…"}` with the prompt you are likely to send next. That is one more request to the model, and there is none after the first prompt, after an error, in plan mode or when the provider's prompt cache is cold ([Suggested next prompt](tui.md#suggested-next-prompt)) |
| `--from-pr PR` | Pick among this folder's conversations that opened or worked on a pull request: a number or its address ([Pull requests](tui.md#pull-requests)) |
| `--fork-session` | With `--resume`/`--continue`: continue in a new session with a copy of the conversation; the original is left as it was |
| `--no-session-persistence` | With `-p`: leaves nothing of the run behind. Before the command returns, also after a failure or ctrl+c, the session is deleted with its folder (transcript, workspace, memory), tasks, events, artifacts, file snapshots, subagents and background shells; what still runs is stopped. With `--input-format stream-json` this happens after the last message. With `--resume`/`--continue` the run works on a copy of the conversation and only the copy is deleted; the original is left as it was (`session_id` in the output is the copy's). Not removed: files the run changed in the project, and sessions it started with `spawn_session`, which are conversations of their own. If the client is killed (SIGKILL), a plain `-p` run still loses its session and folder when it ends, but its task record and events (the prompt and the answer) and its subagents' sessions stay; after `--input-format stream-json` or `--goal-max` everything stays |
| `--session-id UUID` | Start the conversation under this session id (a UUID not in use); `--resume UUID` goes on with it |
| `--add-dir DIR` | Another folder the file tools may use (repeatable), as `permissions.additionalDirectories`. Its [skills, commands and agents](skills-and-mcp.md#skills-of-added-folders) count too |
| `--fallback-model MODELS` | Models to go on with, in order (comma separated), when the model is overloaded or not available, not after a rate limit; goes before the setting `fallbackModel` |
| `--allowed-tools` / `--allowedTools RULES` | Permission rules allowed without asking for this conversation, e.g. `"Bash(git *) Edit"` (comma or space separated, repeatable) |
| `--disallowed-tools` / `--disallowedTools RULES` | Rules refused; a bare tool name (`WebSearch`) or a glob (`Web*`, `mcp__*`, `*`) removes the tool from the model's list |
| `--agent NAME` | Run the conversation as an [agent file](agents.md#a-whole-conversation-as-an-agent) or as an agent of the server (id or name); goes before the setting `agent`, and `""` turns that off |
| `--json` | Machine-readable output |

With `--continue` and `--resume` give the flags again: only a conversation in the background keeps those it was started with ([the table](tui.md#flags-when-you-open-a-conversation-again)). `--restricted` always stays.

### What a script reads from `-p`

What may change in which version, exit codes and two example programs: [programs.md](programs.md).

`--output-format stream-json` prints one JSON object per line, `json` only the
last of them. The names are those of Claude Code's Agent SDK. Each line has a
`uuid` and the `session_id`.

| Line | Fields |
| --- | --- |
| `system`/`init`, the first one | `cwd`, `model`, `permissionMode`; `tools` (names); `mcp_servers` (`name`, `status`: `connected`, `failed`, `needs-auth`, `pending` while it waits for your approval, `disabled`, also when the settings block it); `mcp_server_errors` (`--mcp-config` entries that name no server: `name`, `type`, `message`); `slash_commands` (what a prompt can start with: skills, commands, and OnlyBash's own that [work with `-p`](#slash-commands), such as `model`); `skills`; `agents`; `output_style`; `onlybash_version`; `capabilities` with stream-json input (`interrupt`, and `can_use_tool` when [questions](#questions-to-the-program-and-interrupts) come to you); `plugins` (`name`, `path`); `plugin_errors` (`plugin`, `type`, `message`, and `path` for a `--plugin-dir`). The two error lists are absent when there is nothing to say |
| `system`/`api_retry` | A model request waits to be sent again: `attempt`, `max_retries`, `retry_delay_ms`, `error_status` (`null` without an answer), `error` (`rate_limit`, `overloaded`, `server_error`, `authentication_failed`, `unknown`); `no_response` (`waited_ms`, `retry_wait_ms`) when the provider did not begin to answer in time |
| `system`/`compact_boundary` | The conversation was summarised: `compact_metadata` with `trigger` (`manual`, or `auto`, also for a request that was too long), `pre_tokens` and `post_tokens`: an estimate for the messages alone, without the system prompt and the tools, which stay |
| `system`/`permission_denied` | A call was refused: `tool_name`, `tool_use_id`, `message` (what the model was told), and `agent_id` when it was a subagent's. Not for a refusal by a `PreToolUse` hook, and never with `--permission-prompt-tool` |
| `system`/`hook_started`, `system`/`hook_response` | A hook began or ended: `hook_id`, `hook_name` (`Setup:init`, `PreToolUse:Bash`), `hook_event`; the second also `stdout`, `stderr`, `output` (both), `exit_code` and `outcome` (`success`, `error`, `cancelled`) |
| `result`, the last one | `subtype`, `is_error`, `result`, `num_turns`, `duration_ms`, `duration_api_ms`, `stop_reason` (why the model's last reply ended; `tool_deferred` when a hook put a call off, which `deferred_tool_use` names), `terminal_reason` (why the run ended), `usage`, `modelUsage`, `total_cost_usd`, `permission_denials` (`tool_name`, `tool_use_id`, `tool_input`; every refused call, by a hook and of a subagent too); after a success also `ttft_ms` (how long the first reply took) and [`earlier_results`](#answers-before-the-last-one); after a failure `errors`, a list with the text that is in `result` too, and `api_error_status` when the provider answered with an HTTP error |

`usage` counts the conversation's own requests, with
`cache_read_input_tokens` and `cache_creation_input_tokens`. `modelUsage` and
`total_cost_usd` count subagents, workflows and goal checks too, as in Claude Code.
`webSearchRequests` are the searches that the provider made and charged, which are in the cost.

**`total_cost_usd` is `null` when the price of a model is not known**, also when
only one of several has none; that model's `costUSD` in `modelUsage` is `null`.
A turn that used no model costs `0`. [`modelPricing`](configuration.md) sets a
price.

`terminal_reason` is `completed`, `max_turns`, `budget_exhausted`, `structured_output_retry_exhausted`,
`prompt_too_long`, `api_error`, `hook_stopped`, `turn_setup_failed`,
`aborted_tools` or `aborted_streaming` (stopped while a tool ran, or not), and
`null` when it is not known. `subtype` is `success`, `error_max_turns`,
`error_max_budget_usd`, `error_max_structured_output_retries` or `error_during_execution`. When the provider broke off
in the middle of the last answer each time, `partial_output` has the longest part
that came; the text format prints it before the error, which goes to stderr. The
same holds for an answer that the output limit or a content filter cut short, and
for the answer of a run that you stop while it waits for background work.

`contextWindow` in `modelUsage` is there when the provider's list of models, or
Claude's own, says how large it is. `maxOutputTokens` is how long a reply may be: the
setting `maxOutputTokens`, or less when the model said that it takes less.

The exit code is `0` when the run succeeded and not `0` when it failed, also when a
skill or command could not build its prompt because a command in it failed. With
several messages it is `0` only when all succeeded.

#### What a script sends to `-p`

With `--input-format stream-json` every line of stdin is a message, and every
message gets one `result`, in the order of the messages. Do not wait for it
before you send the next: what comes during a turn waits (reading pauses at 32
MB). When stdin ends, the run ends after the last message.

`content` is a string or a list of parts: `{"type":"text","text":…}`, or a
picture, `{"type":"image","source":{"type":"base64","media_type":"image/png","data":…}}`
(PNG, JPEG, GIF, WebP; not with `--server`).

| What comes | What happens |
| --- | --- |
| A message that cannot be sent: no text, a part of another type, too large for the daemon (4 MB) | Its `result` has `is_error` and says why; the next message is sent |
| A line that is no JSON, also half a line at the end, or one longer than 16 MB | The messages before it run, then a `result` with `is_error` names the line, and the run ends: nobody knows where the next message begins |
| A message after `--max-budget-usd` is spent | A `result` with `error_max_budget_usd`, and the run ends |
| Fields that are not known | Left out |
| A line of another `type` | Left out; stderr names each type once |

#### Questions to the program, and interrupts

With `--permission-prompts host` and stream-json input and output, what would ask
a person at a terminal asks the program: permissions, the agent's own questions
(`ask_user_question`), a plan, and a dangerous removal; also those of subagents,
whose `parent_tool_use_id` names the call that started them. Without the flag
nobody is asked and the call is refused, because a program that does not know
of the questions would leave them open. The question is a line on stdout:

```json
{"type": "control_request", "request_id": "apr_1", "parent_tool_use_id": null,
 "request": {"subtype": "can_use_tool", "tool_name": "bash", "tool_use_id": "call_1",
             "input": {"command": "npm publish"}, "title": "Bash command", "description": "npm publish"}}
```

`tool_name`, `tool_use_id` and `input` are those of the `tool_use` line before it.
The answer is a line on stdin:

```json
{"type": "control_response", "response": {"subtype": "success", "request_id": "apr_1",
 "response": {"behavior": "allow"}}}
```

| `response` | What happens |
| --- | --- |
| `{"behavior": "allow"}` | The call runs, this once. For a plan: it is approved, and each edit asks. `updatedInput` may repeat the input; with another one the call is refused |
| `{"behavior": "allow", "updatedInput": {"answers": {"Which colour?": "Red"}}}` | The answer to `ask_user_question`: for every question its text and a label, a list of labels, or words of your own |
| `{"behavior": "deny", "message": "…"}` | Refused; the model reads the message and goes on. With `"interrupt": true` the turn ends |
| Anything else, or `subtype` `error` | Refused, and the model reads why |

**Nothing is allowed by silence.** After 10 minutes without an answer
(`ONLYBASH_PERMISSION_PROMPT_TIMEOUT_MS`, `0` for no limit), or when stdin ends,
the call is refused and the model and the `permission_denied` line say so: keep
stdin open until you have read the `result`. An MCP server's request for input is
declined. When a command of the agent runs such a program, its answers are not
those of a person: what only a person decides stays refused.

To stop the turn that runs, with its command and its subagents, send:

```json
{"type": "control_request", "request_id": "r1", "request": {"subtype": "interrupt"}}
```

The answer is a `control_response` with `response.request_id` `r1`; its
`response.response.still_queued` lists the `uuid` of the messages that wait and
run next. The turn ends with a `result` whose `terminal_reason` is
`aborted_tools` or `aborted_streaming`. A request that is not known gets
`subtype` `error` and `error`.

Claude Code's public documents name these messages and the fields of the answers,
but do not show the lines; the envelope here is OnlyBash's own.

Unlike Claude Code: `init` has `onlybash_version` where Claude Code has
`claude_code_version`, and no `apiKeySource`; a failed `result` line still has
`result`.

```bash
# Fail when a server did not load, or when anything was refused.
onlybash -p "…" --output-format stream-json --verbose > run.jsonl
jq -e 'select(.subtype=="init") | all(.mcp_servers[]; .status=="connected")' run.jsonl
jq -e 'select(.type=="result") | .permission_denials == []' run.jsonl
```

#### Answers before the last one

As in Claude Code, a run with `-p` waits for the subagents, workflows and commands that it started in the
background, and for a command that went there at its timeout, and goes on when one ends. `result` is then only the last answer, often a
short one; `earlier_results` lists those before it, oldest first, and is absent when
there is none.

```bash
onlybash -p "…" --output-format json | jq -r '.earlier_results[]?, .result'
```

After five seconds of such a wait, a line on stderr names the work: `Waiting for
background work to finish: Read the logs`. It is there only when stderr is a
terminal, and with `json` and `stream-json` only when stdout is none.

Ten minutes after the latest answer the run stops subagents and workflows that still work, and ends with the answer it has:
the exit code stays that of the answer, stderr has a line that begins with `Background tasks still running` and names them, and
the JSON result has the names in `stopped_background_tasks`. The time begins again with every answer. `ONLYBASH_PRINT_BG_WAIT_CEILING_MS`
sets it in milliseconds, `0` for no limit. A command is waited for longer, until
it ends or reaches the time limit of background commands: 30 minutes, 10 with one prompt as text, or what the agent asked for, two hours at most.
So `-p "Start the dev server"` stays open that long and then stops the server; for one that should outlive the run, ask for a command
that detaches itself (`setsid nohup … &`). A command with `notify_on` is a watch and is not waited for. Once `--max-budget-usd` or
another limit of the run is reached, the commands are stopped. A subagent's own waits and a run in the terminal have no such limit.

## Slash commands

Type `/` in the TUI to filter them; skills and your own commands
(`.claude/commands/`) appear in the same menu as `/<name> [args]`, and replace a
built-in one of the same name ([skills-and-mcp.md](skills-and-mcp.md)). A name
that is none of these is not sent to the model:
`Unknown command: /hepl. Did you mean /help?` (`↑` brings the line
back). A path such as `/var/log/syslog` at the start is ordinary text. With `-p`,
stream-json input and background sessions the text goes to the model with a
note that nothing was run for it.

These built-in commands work as the prompt of `-p`, and with stream-json input:

| Prompt | What it does |
|---|---|
| `/compact [instructions]` | Summarises the conversation: `onlybash -c -p "/compact keep the names"` |
| `/model NAME` | The model for this conversation; the default for new ones stays. `PROVIDER/NAME` names the provider too, `/model` alone says which one is in use |
| `/effort LEVEL` | Saves the level for the model in use, as in the terminal; `auto` clears it, `status` says it. `max`, `ultracode` and `--session` hold for one run: only with stream-json input, else `--effort` |
| `/rename [name]` | Names the conversation, without a name after its first prompt |
| `/mcp` | One line for each MCP server: its state and how many tools it has |
| `/config key=value …` | Saves settings of how things look and how the model answers; `/config --help` lists them. Permissions, hooks, the sandbox, variables and other settings that decide what may run are refused: use the terminal, or `onlybash config set` |
| `/init` | Writes an AGENTS.md |
| `/goal CONDITION` | Works until a check says that the condition holds ([Without the terminal](tui.md#without-the-terminal)) |
| `/output-style`, `/skill-doctor`, `/import` | As in the terminal, as text |

But for `/compact`, `/init` and `/goal` they ask no model. With `--resume` or `--continue` they are about that conversation; without, `/model` and `/rename` begin
one and say its id. A value that is wrong, and a command that only the terminal has, end with exit code 1. A skill of the same name goes first.

| Command | What it does |
|---|---|
| `/help` | Shortcuts, commands and custom commands in tabs |
| `/model` | Choose a provider and model: Enter saves the default for new sessions and applies it here; Tab/ctrl+s applies to this session only; ←/→ choose the effort |
| `/compact [instructions]` | Summarise the conversation to free context; also with `-p` and in background sessions |
| `/autocompact [on\|off\|<tokens>]` | Automatic compaction; with no argument a slider |
| `/goal [condition\|clear]` | Keep working until a condition holds; with no argument the goal sheet |
| `/goal-max <request>` | Clarify the request, plan goals, then implement and verify each |
| `/status` | Version, session, model and connections |
| `/usage` (`/cost`) | Context and session usage, and spending per day, project and model of each provider, and the most expensive conversations: today, 7 days, 30 days, all; `p` for this project |
| `/config [key=value …]` (`/settings`) | The settings, to switch and search; with `key=value`, save settings in your own file (`--help` lists the keys) |
| `/hooks` | Command hooks: read, approve, deny |
| `/mcp` | MCP servers: status, tools; `approve`, `deny`, `reconnect`, `enable`, `disable` |
| `/memory` | View and edit project and user memory; view, edit and delete learned notes; toggle auto memory |
| `/plugin [install SOURCE\|configure\|enable\|disable\|update\|uninstall NAME]` (`/plugins`) | Plugins: list, switch on or off, install after a review ([plugins.md](plugins.md)) |
| `/skills` | The skills available here |
| `/skill-doctor` | What each skill costs and how often it ran, the unused ones first; also with `-p` ([the Stats tab](tui.md)) |
| `/rename [name]` | Rename the conversation; without a name, one from the first prompt |
| `/export [--all] [file]` | Save the conversation to a file (Markdown for `.md`, else plain text); without a name, choose the clipboard or a file |
| `/background [prompt]` (`/bg`) | Keep the session in the agents hub and free the terminal |
| `/permissions [list\|allow\|ask\|deny\|remove <rule> [--user]]` (`/allowed-tools`) | The permissions dialog (Recently blocked, Allow, Ask, Deny, Workspace: add, search and delete rules); `list` prints the mode and the rules in effect; with a verb, add or remove a rule in `.onlybash/settings.local.json` (`--user`: user settings) |
| `/btw [question]` | [Ask aside](tui.md#side-questions): answered from a copy of the conversation without tools, and not added to it. Without a question: the last one again |
| `/recap` | A one- or two-sentence recap of where the conversation stands (not added to it, at most 400 characters); one also comes [by itself](tui.md#recap) after an absence |
| `/rate-limit-options` | After a rate limit has stopped the turn: [wait and continue automatically](tui.md#when-a-rate-limit-stops-the-turn), do not, or choose another model |
| `/plan [open\|prompt]` | Have a plan written first, for the prompt or for your next one: from 110 columns in the permission mode that is on, else in plan mode. In plan mode without a prompt: show the agent's latest plan; `open` shows it beside the conversation or in your editor |
| `/workflows` | The [workflows](workflows.md) of this session: phases, agents, stopping |
| `/tasks` (`/bashes`) | This session's background shells, MCP calls, workflows, subagents, reminders, goal and copies made with `/fork`: open or stop one |
| `/reload-plugins` | Say which plugins were added, removed, updated or switched since they were last read, and load them. An open conversation also does so with your next prompt |
| `/reload-skills` | Fetch the skills again and say which were added or removed |
| `/stop` | Stop this session's work and leave; the conversation is kept |
| `/list-agents` (`/peers`) | This session, its subagents and your other sessions, which the agent can write to |
| `/stats` | A map of your active days, streaks, the favourite model, and this session's tool calls: the [Stats tab](tui.md#your-activity) of `/usage` |
| `/debug [what is wrong]` | Turn on the debug log and let the model look for the cause |
| `/login`, `/logout` | Sign in to your OnlyBash account in the browser, and out ([account.md](account.md)) |
| `/import [claude\|codex\|gemini\|cursor] [--dry-run] [--yes]` | Mark what to bring over from Claude Code, Codex, Gemini CLI or Cursor ([how](tui.md)). With `-p` it only lists |
| `/doctor [fix\|prompt-audit [path]]` | Run `onlybash doctor` and show its report. With `fix` the agent repairs what it can and asks before each change. With `prompt-audit` it reads your instruction files and notes and proposes edits |
| `/restart`, `/update` | Start this terminal's OnlyBash again on the same conversation. An update that was installed meanwhile is used from then on |
| `/notifications` | List what waits for you (a new version, MCP servers that need a sign-in or an approval, warnings of the start) and the last 50 lines that showed above the prompt for a moment |
| `/restart-daemon` | Restart the background daemon on this build |
| `/color [name\|default]` | The prompt bar's colour for this session (red, blue, green, yellow, purple, orange, pink, cyan; none: random) |
| `/changelog`, `/release-notes` | Releases with what each brought, and where your last update started; Enter reads one, typing searches |
| `/terminal-setup` | Give this terminal a key binding so that [Shift+Enter breaks the line](tui.md#shiftenter) (VS Code, Cursor, Devin Desktop, Alacritty, Zed), or say what it needs |
| `/keybindings` | Create `~/.onlybash/keybindings.json` if missing, reload it and list the bindings and actions |
| `/statusline [what to show\|command\|delete]` | Have the agent write a status line, or set, show or remove its command (setting `statusLine`) |
| `/focus` | Show only the last prompt, one line for the tool calls and the answer, or everything again; kept for the next conversation ([The focus view](tui.md#the-focus-view)) |
| `/theme [name]` | List the colour themes or switch (dark, light, dark-daltonized, light-daltonized, dark-contrast, light-contrast, dark-ansi, light-ansi, auto, custom:NAME); saved as `theme` in user settings |
| `/scroll-speed [lines\|default]` | How many lines a notch of the mouse wheel moves: a slider that the wheel tries, or a number above 0 up to 20; saved as `env.ONLYBASH_SCROLL_SPEED` in user settings ([Scroll speed](tui.md#scroll-speed)) |
| `/rewind [n]` (`/checkpoint`, `/undo`) | Choose a prompt from a list with the files its turn changed, or open the menu for prompt n: restore files, conversation or both, summarize from it or up to it |
| `/rewind n conversation` | Drop prompt n and everything after it from the conversation and put it back in the input (files are left as they are) |
| `/rewind n files`, `/rewind n both` | Put the files back that the turns since prompt n changed, or the conversation too; shows what it would do first |
| `/rewind undo` | Bring back the files the last restore replaced, or the messages of the last summary |
| `/resume [n\|id\|title]` (`/continue`) | Pick another conversation, or switch to one; other text searches in what was said. The list has a [preview, names, other projects, worktrees and branches](tui.md#the-keys-of-the-picker) |
| `/branch [name]` | Copy the conversation to a new session and continue there; the original stays |
| `/fork [prompt]` | Copy the conversation into a [background session](tui.md#fork-and-subtask) and stay here; the copy starts on the prompt, or waits for one, and changes files in a worktree of its own |
| `/subtask <task>` | Give a task to a [subagent that has this conversation](tui.md#fork-and-subtask); its answer comes back here |
| `/output-style [style]` | List the [output styles](output-styles.md), or switch to one from the next message on; saved as `outputStyle` in the project's `settings.local.json`. Also with `-p` |
| `/diff` | The changed files with their counts, from 110 columns in a panel beside the conversation (`/diff` again closes it); in the dialog `enter` opens one, `ctrl+x b` changes what they are compared with. See [The changes](tui.md#the-changes-diff) |
| `/search [text]` | Search the conversation |
| `/code-review [level] [--fix] [--comment] [--include-nits] [--include-pre-existing] [--max-findings N] [--stack] [target]` (`/review`) | Review the branch's changes, a pull request, branch, commit, range or path for bugs ([skills-and-mcp.md](skills-and-mcp.md#bundled-code-review-and-security-review)) |
| `/security-review [target]` | The same for security holes ([skills-and-mcp.md](skills-and-mcp.md#bundled-code-review-and-security-review)) |
| `/batch <what to change>` | Make a large change in 5 to 30 parts, each by an agent in a worktree of its own, after you agreed to the plan ([skills-and-mcp.md](skills-and-mcp.md#batch)) |
| `/simplify [target]` | Clean up a change without changing what it does ([skills-and-mcp.md](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/verify [what]`, `/run [what]` | Start the app to see that a change works, or just to use it ([skills-and-mcp.md](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/fewer-permission-prompts` | Allow the harmless commands this project uses most; asks before it writes ([skills-and-mcp.md](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/run-skill-generator [what to know]` | Write a skill with the steps that build, start and use this project's app, for `/run` and `/verify` ([skills-and-mcp.md](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/insights` | Write a report on how you work, from the conversations on this computer; asks before it sends a digest to your model ([skills-and-mcp.md](skills-and-mcp.md#insights-and-team-onboarding)) |
| `/team-onboarding [what to add]` | Write `ONBOARDING.md` for a new teammate, from this project's conversations; asks first too ([skills-and-mcp.md](skills-and-mcp.md#insights-and-team-onboarding)) |
| `/update-config [request]` | Change a settings file in your own words; asks before it writes ([skills-and-mcp.md](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/init` | Ask the agent to write or improve the project's AGENTS.md. When Codex or Gemini CLI has something set up that you have not brought over, it names `/import` too |
| `/context [all]` | What would help with the largest parts, and a grid of the context in use against the autocompact threshold, split into system prompt, tools, MCP tools and messages, and the files that instruction files imported. `all` lists every instruction file, MCP server and the largest tool results |
| `/loop [interval] [prompt]` (`/proactive`) | Repeat a prompt in this conversation while it is open, a bundled [skill](skills-and-mcp.md#skills): [Repeating a prompt](tui.md#repeating-a-prompt) |
| `/ship [level] [pr] [+bot]`, `/ship stop`, `/ship terms` | Commit, push and open a pull request, review it, and look after it until you merge it: [`/ship` and `/steward`](skills-and-mcp.md#bundled-ship-and-steward) |
| `/steward [pr] [+bot]`, `/steward stop` | Look after the open pull request of this branch, without a review ([skills-and-mcp.md](skills-and-mcp.md#bundled-ship-and-steward)) |
| `/schedule`, `/schedule add …` | List the scheduled prompts, or add one with the arguments of `onlybash schedule add`; it is saved only after `y` |
| `/effort [LEVEL] [--session]` | Set the reasoning effort for the next turns and save it for the model in use: low, medium, high, xhigh, or [a word that your provider knows](configuration.md#a-level-of-your-own). `max`, and any level with `--session`, is for this session only. `auto` removes the saved level; without a level it opens the slider, which has a place for your own word too; `status` says the level and where it comes from |
| `/add-dir [path]` | Let the file tools use another folder from the next turn, with its skills, commands and agents, as `--add-dir` does. Without a path a form asks for it: `Tab` completes the marked folder, `Enter` adds what is typed |
| `/cd <path>` | Go on with the conversation in another folder, with its settings and rules ([Cd rules](configuration.md#where-cd-may-go)) |
| `/sandbox [auto-allow\|regular\|off]` | Run this project's commands in the [command sandbox](configuration.md#command-sandbox), or not |
| `/copy [n]` | Copy the latest answer (or the nth latest), or one code block or quote of it |
| `/clear [name]`, `/reset`, `/new` | Start a new conversation with an empty context; the earlier one stays in `/resume` |
| `/exit`, `/quit` | Leave; asks first when that stops work ([Leaving](tui.md#leaving-a-conversation)) |

Keyboard shortcuts (shift+tab permission modes, ← agents hub, ctrl+b
background, ctrl+s stash, `!` shell mode, `@` mentions, …) are listed in
[tui.md](tui.md) and on the `/help` sheet.

## Tools

What the agent can call. Full descriptions are sent with each tool's schema
and listed in [prompts.md](prompts.md); `*` marks a required parameter.

| Tool | Parameters | What it does |
|---|---|---|
| `bash` | `command*`, `description`, `timeout_seconds`, `run_in_background`, `notify_on`; with the command sandbox on also `unsandboxed`, `justification` | Run a shell command in the workspace; [outside the sandbox](configuration.md#leaving-the-sandbox) only with your approval. `notify_on` (with `run_in_background`) is a regular expression, and the agent is told of output lines that match |
| `shell_output` | `shell_id*`, `block`, `timeout_seconds` | Read a background shell's state and output |
| `kill_shell` | `shell_id*` | Stop a background shell, or a running subagent that the agent started itself: `shell_id` is then its name, description or id |
| `transcript` | `action*` (`view`, `append`, `replace`, `prune`), `content`, `role`, `entries`, `max_bytes` | Read or change the run's working memory |
| `todo_write` | `todos*` (1–100, each with `content*`, `status*`, `activeForm`) | Record or update the task list (the plan of record); the TUI shows it in place |
| `task_create`, `task_get`, `task_list`, `task_update` | `subject*`, `description`, `blocked_by`; `task_id*`; none; `task_id*`, `status`, `owner`, `subject`, `description`, `blocked_by`, `unblock` | With [agent teams](agents.md#agent-teams) on, in place of `todo_write`: the task list shared with the subagents |
| `auto_memory` | `name`, `kind`, `description`, `content`, `version`, `delete` | Read, save or delete [learned notes](configuration.md#learned-notes) for this project; without `name` their index, and with an empty `content` and no `version` it reads too |
| `task` | `agent_id*`, `input*`, `description`, `wait`, `run_in_background`, `isolation`; `name` with [agent teams](agents.md#agent-teams) on | Start a subagent and get its answer; with `name`, a teammate that stays |
| `spawn_session` | `prompt*`, `name`, `project_dir`, `model`, `effort`, `permission_mode`, `isolation`, `notify`, `host`, `workspace` | Start another session, here or on a [remote host](configuration.md#remote-hosts); it goes on by itself (off with `spawnSessions: false`) |
| `session_status` | `action` (`status`, `output`, `stop`, `list`, `hosts`), `session_id`, `limit` | Look at a session it started, or stop it with its background commands; list the hosts |
| `reminder` | `action*` (`create`, `list`, `delete`, `next`, `stop`), `prompt`, `in_seconds`, `every_seconds`, `at`, `daily`, `weekly`, `id`, `reason` | Come back to something later while the conversation is open; `/loop`, `/ship` and `/steward` use it ([tui.md](tui.md#repeating-a-prompt)) |
| `send_message` | `to`, `message` | Message a subagent, the parent agent or another session on this machine |
| `workflow` | `name`, `script` or `scriptPath`; `args`, `resumeFromRunId` | Run a [workflow](workflows.md): a script that starts agents. Not offered to subagents |
| `ask_user_question` | `questions*` (1–4, each with `question`, `header`, `options`, `multiSelect`) | Ask the user multiple-choice questions (interactive sessions) |
| `enter_plan_mode` | none | Turn plan mode on before a larger change; the main agent only |
| `enter_worktree` | `name` or `path` | Go on in a [git worktree](#worktrees), a new one or one that exists; the main agent only |
| `exit_worktree` | `action*` (`keep`, `remove`) | Leave it, and keep or remove it |
| `exit_plan_mode` | `plan*` | Present a plan for approval (plan mode) |
| `skill` | `name*`, `file`, `args` | Load a skill's instructions or one of its files |
| `lsp` | `operation*`, `path*`, `line`, `symbol` | Ask a [plugin's language server](plugins.md#language-servers) for definitions, references, types, callers and symbols; only when one is there and you trust the repository |
| `web_search` | `query*`, `allowed_domains`, `blocked_domains` | Search the web ([web-tools.md](web-tools.md)) |
| `web_fetch` | `url*`, `prompt*` | Fetch a page and answer a question about it |
| `finish` | `answer*` | End the run with an answer (guided mode) |
| `structured_output` | the task's JSON Schema | Deliver the result in the required format and end the run (`--json-schema` only) |
| `mcp` | `server*`, `tool`, `arguments` | List, describe and run the tools of on-demand MCP servers ([skills-and-mcp.md](skills-and-mcp.md#on-demand-tools)); only with such a server |
| `mcp_resources` | `server`, `uri` | List and read the resources of connected MCP servers ([skills-and-mcp.md](skills-and-mcp.md#resources-and-prompts)); only when a server has some |
| `mcp__<server>__<tool>` | as the server declares | Tools of connected MCP servers ([skills-and-mcp.md](skills-and-mcp.md)) |

`view_image` (`path*`, `pages`, `offset`, `limit`) shows the model a PNG, JPEG, GIF or WebP file, a [PDF file or a notebook](tui.md#pictures-pdf-files-and-notebooks) of the project, or one elsewhere whose full path you typed or dropped in this turn's prompt (a picture has at most 3,750,000 bytes and 8,000 pixels a side). The agent has no `read`, `write` or `edit` tool: it reads, creates and changes files with `bash`. (The tools' code is kept behind `runtime.Options.FileTools`, off in the daemon.)

Which tools a run gets depends on the session: `ask_user_question`,
`enter_plan_mode` and `exit_plan_mode` only when someone is watching, `skill` only when skills
exist or [folders below](skills-and-mcp.md#skills-of-folders-below) may have some, `finish` only in guided mode, the shell tools only with a shell
registry. The permission mode decides which calls need approval
([configuration.md](configuration.md)).

### Worktrees

Ask the agent to work in a worktree and it calls `enter_worktree`. That makes
`.onlybash/worktrees/NAME` on the branch `worktree-NAME`, from the remote's default branch, as
`--worktree` does ([where a worktree starts](#where-a-worktree-starts)). The conversation then works there, in later turns and when you
resume it, with the settings, permission rules and hook approvals of the project. It
comes back with `exit_worktree`. `/clear` and `/branch` start a conversation of their
own, in the project's folder.

- In `manual` mode you are asked before the agent enters or leaves; in plan mode it cannot.
- With `path` it enters a worktree that exists. For one outside `.onlybash/worktrees` you are
  always asked, whatever the rules say, except in `bypassPermissions` mode.
- `remove` deletes the folder and its branch. If there are changed or untracked files or new
  commits, or that cannot be told, you are asked first, in every mode; where nobody can
  answer, it stays. Files that git ignores do not count, but worktrees inside it do. A worktree that the agent did not
  make, or in which another session works, stays too.
- `/rewind` cannot undo what the agent did in the worktree in the turn in which it entered.
- **The main checkout is left alone.** In a worktree, also one of `--worktree` or of a
  subagent, a command is refused that goes into the main checkout (`cd`) or points git there
  (`git -C`, `--git-dir`, `--work-tree`, `GIT_DIR`, `GIT_WORK_TREE`). This is read from the
  text of the command: it stops mistakes, and is no sandbox.
- In a repository that you do not [trust](configuration.md#trusting-a-folder), OnlyBash makes
  worktrees without the repository's git hooks and filters (Git LFS, for example).

**When you quit** in a worktree that OnlyBash made for the conversation, with `--worktree` or
`enter_worktree`: a clean one goes, with its branch. You are asked first when it has work in it, when that cannot be
told, when a hook made it, or when you gave the conversation a name; anything but `2` keeps it. It
stays when another session is in it or work still goes on there, and after `-p`, `/stop`, a
signal or a closed terminal. Files that git ignores, such as `.env`, do not count: copy what you need.

#### Where a worktree starts

`worktree.baseRef` in the [settings](configuration.md):

| Value | `--worktree`, `enter_worktree` | Subagents, background sessions and copies of [`/fork`](tui.md#fork-and-subtask) |
| --- | --- | --- |
| not set | the remote's default branch | your current commit, so they see what you have not pushed |
| `"fresh"` | the remote's default branch | the same |
| `"head"` | your current commit | the same |

The remote is `origin`. Its default branch is fetched when nothing was for 24 hours, for at most 5
seconds and without asking you anything; when that fails, OnlyBash uses the branch as it was last fetched.
Without a remote, or without a branch known from it, the worktree starts from your current commit, and you are told. Nothing is
fetched in a repository you do not trust. A worktree that is there already is opened as it is.

#### Folders that are linked, or left out

```json
{ "worktree": { "symlinkDirectories": ["node_modules", "web/node_modules"], "sparsePaths": ["packages/api", "shared"] } }
```

- **`symlinkDirectories`**: the new worktree gets a link to these folders of your checkout, so that tests run there without
  installing everything again. It is the same folder: what a worktree installs or deletes in it changes for your
  checkout too. Only a folder in the repository that git ignores is linked; one that is a link itself, or has
  tracked files, is not, and you are told. One that is not there is left out. Removing the worktree removes the link, never what is
  in the folder. When `.gitignore` names only folders (`node_modules/`), git would show the link as a
  change, so OnlyBash adds the path to the repository's `.git/info/exclude`. In auto mode
  a command that plainly writes there (`echo x > node_modules/y`) is blocked as one that reaches outside the project; what a program such
  as `npm install` writes is only stopped by the [command sandbox](configuration.md#command-sandbox), where the linked folders are
  read-only.
- **`sparsePaths`**: the new worktree has only these folders and the files at the top, by git's sparse checkout.
  Add `.onlybash` or `.claude` when the repository keeps rules, skills or settings there. With a git older than 2.25 the worktree has
  everything, and you are told.

Both hold for `--worktree`, `enter_worktree`, subagents and background sessions; paths are relative to the
top of the repository, and the lists of all settings files count together. From a repository's own settings they
count only after you [trust](configuration.md) it. A worktree that is there already stays as it is, one that a
`WorktreeCreate` hook makes is the hook's matter, and that of a pull request gets no links.

#### Files that git ignores

Name them in `.worktreeinclude` in the top folder of the repository, in the syntax of `.gitignore`, and new
worktrees that git makes get a copy, such as `.env` or `config/secrets.json`. Only files that git
ignores are copied. In a folder that is ignored as a whole, such as `node_modules`, a pattern
without a folder (`.env`, `**/config.json`) finds nothing unless it starts with the name of that folder or one it is in.

The worktree of a pull request (`--worktree "#123"`) gets no copies, and OnlyBash says so: these files may hold
secrets, and somebody else may have written the code there. Copy what you need yourself.

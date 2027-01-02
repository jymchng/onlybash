# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Each release has its own section. New entries go under
[Unreleased]; `scripts/changelog-cut.sh` turns that section into the next
release's when `dev` is merged into `main`, and CI publishes the section as
the GitHub release notes.

## [Unreleased]

## [0.8.227] - 2027-01-02

### Security

- **What you give an `onlybash -p` run in an existing conversation holds for that run only**: its permission mode and its flags, also with `--goal-max`. Messages from another computer obey the flags of the conversation they go to. Reminders and waiting messages keep the permission mode of the agent they come from. (card #536, #1089)

### Changed

- **Messages typed while a `!` command or `/compact` runs wait for it** and go to the model together, as in Claude Code. `Ctrl+X` `Ctrl+S` stops the `!` command and sends them at once, with its output so far. (card #538, #1082)

### Fixed

- **Stopping a `!` command, also with `Esc`, ends everything it started.** On Linux and macOS a server under it went on. (card #538, #1082)
- **Several messages sent to a turn that is just starting keep their order.** (card #538, #1082)
- **`onlybash msg --wait host:name` prints the answer to your message.** When the turn at work on the other computer ended without reading the message, for example after a "no" to a question, `--wait` printed what that turn had said. It now waits for the turn that reads the message. If OnlyBash on the other computer is too old to say which turn that is, you get an error instead of a wrong answer. (card #546, #1088)
- **A goal that you cancel just as it goes on to its next step** no longer carries that step out. (card #547, #1092)

## [0.8.226] - 2027-01-02

### Security

- **A repository that you put into `~/.claude/rules` or another folder of settings has a repository's limits.** An import that leads out of it is asked about first, and auto mode's check does not take its text for your word. If you cloned your own rules there, you are asked once. (card #542, #1084)

### Added

- **A `/goal` goes on without a terminal** when its session is in the background: after `/background`, or when you leave a session you attached to, the daemon checks the goal and starts the next turns, also after a restart. Esc pauses it, and only your own next message takes it up again. A limit on turns or cost counts anew for each step: to limit the whole goal, write it into the goal, such as "or stop after 20 turns". (card #544, #1066)
- **Changes while a turn runs.** The browser's Changes page and `/diff` also show what the running turn has changed so far, from the first turn on. (card #533, #1078)
- **Going back shows everywhere.** A terminal that has the conversation open draws it anew when the browser or another terminal goes back to an earlier message. (card #533, #1081)
- The guide says how to let the scripts of your own skills run in auto mode. (card #541, #1079)

### Fixed

- **Long questions in the browser can be read whole.** A long permission question scrolls with the conversation, its choices come after its text, and what was said before stays within reach, also on a phone. Its choices stay under the finger when news arrives, and a tap just after they moved does not count. (card #533, #1069)
- Near the limit on processes (`ulimit -u`), a command that OnlyBash lets in can also start programs. It used to fail with "Cannot fork" while processes were still free. (card #541, #1074)

## [0.8.225] - 2027-01-02

### Changed

- **A key that you paste shows as `●●●●●●●●●●`.** `onlybash auth login anthropic` and the other questions for a key or token showed nothing, so you could not tell whether the paste had arrived. The key itself is never shown. (card #545, #1075)

### Fixed

- Arrow keys pressed while you enter a key no longer end up inside it. (card #545, #1075)
- **Linked instruction files and submodules.** A submodule counts as part of its project in every worktree, and a long list of worktrees no longer slows the start. (card #542, #1068)
- German: the choice that goes back to bypass mode now says "wieder ohne Erlaubnisfragen arbeiten", because some critical deletes are still asked about. (card #533, #1072)

## [0.8.224] - 2027-01-01

### Security

- **What a command of an agent sends to a conversation that it did not begin can only make that turn stricter.** `onlybash msg`, `onlybash -p --resume` and the API now go by the conversation whose command started them. Of a sandbox only the keys that tighten count, skills allow nothing there, the model, system prompt, language and output style stay, and `--restricted`, `--bare`, `--safe-mode` and `--setting-sources` are refused. Such a command can no longer name another conversation as the one that asked. What you start yourself has no such limit. (card #532)

### Added

- **`/goal` works with `-p`.** `onlybash -p "/goal go test ./... passes, or stop after 10 turns"` works until a check says that the goal is met, as in Claude Code. stderr says when it was not reached. In the terminal, too, a goal that nothing can meet now ends with the reason. (card #538)
- **Your own instruction files load through links**, as in Claude Code: a `~/.claude/CLAUDE.md` that leads to `~/AGENTS.md` by its full path, linked rules and linked folders of rules. `onlybash config check` names instruction files that are not loaded, with the reason. A project's own files still cannot lead out of it. (card #542)

### Fixed

- A short notice above the prompt goes away when its time is over. On an idle screen it stayed until the next key. (card #539)
- **A skill with `context: fork` runs once.** Its agent could start the same skill again, three agents deep, and the conversation could run it a second time when the answer arrived. The skill also stays in force in its agent after a summary. (card #541)
- **The model sees the names of all your skills**, however many there are. Before, a long list was cut off and the model never learned of the rest. When the descriptions do not fit, the longest are shortened, and `/skills` and `/skill-doctor` say so. (card #541)
- In a session opened from the agents view, `/permissions` with a rule, `/debug` and `/statusline` no longer act on the conversation the terminal was started with: they say how to open the session by itself. (card #544)

## [0.8.223] - 2027-01-01

### Added

- **Pictures and files go to a conversation on another computer.** Paste a picture or drop a file in `onlybash attach box:name`: the prompt shows what will be sent, and Enter sends it. Files that your deny rules cover, sign-ins that the sandbox hides, and OnlyBash's own settings and history stay here, and OnlyBash says why. (card #525)
- **`/effort` and a space list the levels**, each with what it is for, as in Claude Code. The arrow keys mark one, Enter takes it, Tab completes it, and letters narrow the list. (card #539)
- In German, the terminal also says in German why a call did not run (a rule, a hook, auto mode, plan mode, a folder outside) and why a turn failed (the provider, a limit). What a hook or a provider says itself follows in its own words. `tool.end` has `refusal` and `task.failed` has `limit`, with the reason in parts. (card #534)

### Fixed

- **`/rename` names the session on the screen.** In a session opened from the agents view or from `/tasks`, it gave the name to the conversation the terminal was started with, without a word. Commands that would act on that other conversation, such as `/compact`, `/rewind`, `/background` or a skill, no longer run there: they say how to open the session by itself. (card #544)
- **The effort limit holds everywhere.** `maxEffortLevel` also holds for an effort in `ONLYBASH_EXTRA_BODY` and for the requests beside a turn, such as `/compact` and the title. Upper and lower case do not matter, and a word that is no level stops the run when it is in the managed settings. (card #525)
- A skill typed in plan mode stays in force after `/compact` and automatic summaries; before, it was lost. So do each of several skills typed in one message, and the skills an agent file names. (card #541)
- `--disable-slash-commands` also holds for skills that run in an agent of their own, and for `/loop`. (card #541)
- `onlybash update` on Windows no longer gives up when another program has `onlybash.exe` open for a moment: it waits up to ten seconds, then says what to do. If the old program cannot get its name back, the message says where it is. (card #543)

## [0.8.222] - 2027-01-01

### Added

- **Every effort level for every model, and one of your own.** `/effort` offers low, medium, high, xhigh and max for every model that takes a level, and sends what you chose. If the provider refuses a level, OnlyBash tries the next lower one, says so once in the conversation, and the turn goes on. You can also name a level only your provider knows, such as `/effort minimal`; it is sent word for word. `maxEffortLevel` still holds: with a limit, the limit is sent in place of a level of your own. (card #539)
- **Skills that do not show up now say why.** `/skills`, `onlybash skills`, `onlybash config check` and `onlybash doctor` name each folder that gives no skill, such as a link to nothing, a folder without `SKILL.md`, or a file called `skill.md`, and say what to do. They also name a skill that is only partly read, and skills of subfolders that wait until you trust the repository. `onlybash doctor` counts a skill problem as an issue. (card #541)

### Changed

- **`/effort` looks as in Claude Code.** The slider runs from Faster to Smarter, with the levels in colour, the Ultracode switch beside it and a warning on max. `Custom…` takes a level only your provider knows. A level the model does not take is dim and says what it runs as. The first line names the level you chose, and a short notice above the prompt shows it at the start and after each change. When `maxEffortLevel` is changed while OnlyBash runs, the first line and the status line show the level that is really sent from the next turn on. (card #539)

### Fixed

- **A skill stays in force after `/compact`.** In a short conversation its instructions could be gone, and the model no longer followed them. Each used skill now keeps its first 5,000 tokens, all together 25,000, the newest first, as in Claude Code; one that is cut or left out is named, and the model loads it again when it needs the rest. The folder of a skill stays known too. (card #541)
- The model is told of the files of a skill whose folder is a link. (card #541)
- `/compact` in a conversation that is little more than a skill says that there is nothing to gain, without a request to the model. (card #541)
- The time in a subagent's row counts on while the main conversation is idle. It stood still until the next key. (card #532)

## [0.8.221] - 2027-01-01

### Security

- **A conversation in the background keeps the flags it was started with**, such as `--disallowedTools`, `--tools`, `--settings`, `--setting-sources` and `--bare`, when you open it again with `attach`, `--continue`, `--resume`, `/resume` or in the hub, also after `onlybash stop`. A line names them, `/permissions` shows their rules, and a flag you give replaces the kept one. `-p --resume` and `-p --continue` on such a conversation, and a copy of it with `--fork-session`, no longer go on in `bypassPermissions`. Conversations that were stopped with an older version need their flags again with `--continue` and `--resume`. (card #536)

### Fixed

- A paste of several lines no longer runs over the screen in the free-text row of a question, in the filters of `/model`, `/skills` and `/permissions`, in a new permission rule and in the agents view. Fields of one line get spaces, the others keep the lines. (card #537)
- `ctrl+f` in the agents view finds a pasted word. It was searched with brackets around it. (card #537)
- Screen reader mode: a paste while a question is open becomes the draft and answers nothing. It was dropped without a word. (card #537)
- A long answer of your own leaves the question in view. (card #537)

## [0.8.220] - 2026-12-31

### Added

- **Browser UI: a conversation can be pinned or archived**, and a new one can begin with a model and an effort of your choice, within what the settings allow. A model that the settings deny is neither offered nor taken. (card #533)

### Changed

- A subagent that is written to again keeps its nesting depth: one that could start no more agents still cannot. (card #532)
- German: one word for one thing, on every screen. (card #534)

### Fixed

- **Long text shows at once.** A paste of about 250 characters to 16 KB stayed invisible until the next key since v0.8.217. A letter such as ä or an emoji in the middle of a long text is no longer lost. (card #537)
- **What you type while OnlyBash starts is not left lying.** A prompt sent with Enter during the start is now sent, in the normal window and in screen reader mode. It stayed in the input line with an empty second line. A line that begins with `!` or `/` runs as if typed later. Several lines stay a draft until you press Enter, and an early Enter never answers a question. The screen reader mode no longer says "deleted" when a new line begins. (card #537)
- Search in the conversation (ctrl+f) takes spaces, and the search in `/permissions` takes a slash. (card #528)
- The detailed transcript (ctrl+o) of a long conversation needs about 9 MB less while it is open. (card #528)
- `ps` says what the small shell is for that waits beside each open terminal. (card #528)

## [0.8.219] - 2026-12-31

### Security

- **Questions wait for your answer.** A question that OnlyBash asks on a plain line, such as whether you trust a folder, whether hooks may run or whether to delete conversations, is answered only by what you type and send with Enter after it appears. What you typed earlier is dropped, and on Linux and macOS a line says so. After another word, the question about a folder is asked again. Answers that a script sends through a pipe work as before. (card #537)

### Changed

- **`onlybash mcp add` and `mcp add-json` refuse a name that the scope already has**, as in Claude Code, and name the command that removes the old server. A script that adds the same server again now gets exit code 1. `mcp remove NAME` removes nothing when several scopes have the name and asks for `-s`. (card #538)
- A draft put away with Ctrl+S is back as soon as you have sent something else, as in Claude Code. A `!` line or `/` command waits for another Ctrl+S. (card #538)
- A plugin's command file whose name does not end in `.md` is no longer loaded, and `onlybash plugin validate` names it. (card #538)

### Fixed

- **Picking a command or file in front of text keeps the text.** Typing `/con` in front of a prompt and choosing `/config` replaced the first word of what you had written. `@` files, emoji and `/cd` folders can also be completed in the middle of a prompt. (card #537)
- **Providers that refuse `max_completion_tokens` or `max_tokens` work**: the other name is tried, then none, and a line in the conversation says so once. Every turn failed there. (card #539)
- Screen reader mode: a message typed as soon as the first line appears is sent. Its Enter could be taken as a new line. (card #535)
- Browser UI: a message sent before the conversation is read waits for it and then goes. It was lost. (card #535)
- Browser UI and terminal: a side question (`/btw`) that fails says why. (card #536)
- Windows: files that OnlyBash replaces are read a moment later instead of failing with "used by another process". (card #535)
- The Python example for the control socket in the documentation prints the error of an answer. (card #535)
- The setting `providers.NAME.promptCache` takes effect; nothing read it before. (card #531)
- A mistyped, empty or `null` `skillOverrides` no longer turns a skill on that another settings file turns off. (card #531)
- `onlybash config check` names, and `config set` refuses, unknown words and negative numbers in 20 more settings, among them `theme`, `editorMode` and `autoCompactTokens`. (card #531)

## [0.8.218] - 2026-12-31

### Security

- **`/btw` and `/recap` have no tools at all, also none of MCP servers**, and run in the permission mode that the conversation is in now. An MCP tool that a rule allows could run there. (card #533)
- **`--bare`, `--restricted`, `--setting-sources` and `disableAllHooks` count for hooks from the moment a conversation is opened again**, also for those of `/compact`, a change of the model, notifications and its end, and for `/btw` and `/recap` from a browser. (card #536)
- **A restriction in the managed settings that cannot be read counts as set**, and the start, `onlybash config check` and `onlybash doctor` name it. A mistyped `disableBypassPermissionsMode` or `disableAutoMode` did nothing, without a word; one in a later file could take back a right one. (card #531)
- On Windows, the download of a plugin or marketplace repository ends at 512 MB. It had no limit there. (card #525)

### Added

- **Browser UI: `/` offers the commands**, with your skills: `/compact`, `/clear`, `/btw`, `/recap` and others work in the page, the rest say how to go on in the terminal. (card #533)
- **The first minute in German**: whether the folder is trusted, imports, signing in and the warnings of the first screen, by your own `interfaceLanguage` or locale and never by the folder's settings. (card #534)
- `GET /v1/spending?conversation=ID`: what one conversation has cost. (card #526)

### Changed

- A `permissions.defaultMode` that does not exist starts conversations in manual mode, not in auto, and is named at the start. (card #531)
- A managed `disableAllHooks` of the wrong type no longer counts, as in Claude Code: write `true` without quotes. (card #531)
- `/usage` shows tokens with and without the prompt cache, and names tokens that have no price. (card #526)

### Fixed

- **The cost in `/usage` and the status line is that of the whole conversation**: with the last replies of agents, `/btw`, `/recap` and the title, and with what was spent before it was opened again. `/btw` and `/recap` count for `defaultSessionBudgetUsd` too. (card #526)
- **Hundreds of commands at once no longer end the daemon** where few processes are allowed: commands wait, and the model is told when one was not run. (card #530)
- A command that ended well while something it left behind held its output is no longer reported as not run. (card #530)
- Kept output of commands stops before the disk is full. (card #530)
- In tmux, rows are no longer copied as one line after the window changed its size; already so in v0.8.217, whose list lacks it. (#1012)
- Near the end of a budget, a request at a provider that does not answer no longer holds up all other agents: after two minutes one more goes. (card #526)
- `onlybash session get` says what the conversation used and cost; it always said 0. `modelUsage.webSearchRequests` has the number of searches. (card #526)
- `usage` of a `--goal-max` run has the cost of its subagents and its cached tokens; `cost_usd` is `null` when a phase has no price. (card #526)

## [0.8.217] - 2026-12-29

### Security

- **The flags of a terminal count from the moment it opens a conversation.** A schedule, the browser, another session's message and `/subtask` ran with the flags of the last prompt until you had sent one yourself. (card #527)
- An agent's message can no longer join a turn in a looser permission mode that began at the same moment (since v0.8.216). (card #532)

### Added

- **`--resume`, `--continue` and `/resume` of a long old conversation offer to go on from a summary.** From 200,000 tokens and an hour of pause; Esc keeps all of it, `idleCompaction: false` turns the question off. (card #529)
- `/rate-limit-options`: what to do when your subscription's limit is reached. (card #529)
- Browser UI: `@` offers the files of the conversation's folder, by the rules of the terminal. (card #533)
- Ctrl+Z suspends OnlyBash and `fg` brings it back (not on Windows). (card #513)

### Changed

- **OnlyBash over slow lines**: an answer takes about a third of the bytes, and so does scrolling. The detailed transcript (Ctrl+O) of a long conversation no longer holds up the keys. (card #513)
- **A daemon that runs for weeks no longer keeps every prompt and answer in memory.** After 20,000 turns it starts with a third of the memory in half the time. (card #530)
- **Near the end of a budget only as many requests run at once as still fit.** A workflow of 60 agents with a limit of $1 ended at $1.18 and cost $2.42; now $1.04. (card #532)
- Turns that a session on another computer starts without end are put together to one notice. (card #525)
- With `/effort ultracode` the limit of subagents at once is lifted, as in Claude Code. (card #529)

### Fixed

- **A message of several megabytes can be pasted**: it blocked the prompt. Over 256 KB it is no longer expanded there. (card #513)
- The terminal stayed unusable after OnlyBash was killed with `kill -9` (not on Windows), and the mouse after an external editor. (card #513)
- A workflow that `onlybash -p --resume` starts is no longer stopped, without a word, when a terminal had left that conversation. (card #527)
- The wait that a provider names in words after a rate limit is kept to, and a request that is too large for a limit is asked once and not ten times. (card #529)
- When an administrator's hook gave no answer, the terminal and `onlybash run` say so too. (card #529)
- Two gateways that serve a model of the same name no longer share its reply limit. (card #529)
- A message to a session on another computer counts once, also when its daemon starts again in between. (card #525)
- **On PostgreSQL no turn stays "running" for ever**: a turn waits for as long as the database is away, and one whose server died ends with the reason after five minutes. A copy that is a few seconds behind can take over. (card #530)
- With several servers on one database, a client could see the events of a turn that another server took over many seconds late. (card #514)

## [0.8.216] - 2026-12-29

### Security

- **Goal-max keeps to the flags of its own start** when a conversation is resumed with it: `--disallowedTools`, `--tools`, `--bare`, `--restricted` and deny rules in `--settings` were ignored, and those of the earlier turn counted. (card #527)
- **A subagent that was made earlier obeys the flags that its conversation has now** when it is written to again. (card #527)
- `--setting-sources ""` reads no settings files. It was taken as "all of them", so hooks and MCP servers of yours and of the project started. (card #527)

### Added

- Browser UI: go back to an earlier message with the conversation, the files or both. The page first shows what would happen, and the files can be brought back. Conversations that begin in the browser get a title, as in the terminal. (card #524)
- German: the pages that approve hooks and plugins, `/model`, `/login`, `/memory`, the question on leaving, rate limits and the notes in a conversation. (card #496)

### Changed

- **What a provider's refusal says of a model is read by its meaning, shown to you, and ends after an hour.** A rate limit "of 8,000 output tokens per minute" cut every later reply at 8,000, low credit kept replies short after you had paid, and one picture of a wrong format made OnlyBash send no more pictures. (card #529)

### Fixed

- **A message that arrives when a turn has just begun joins it.** Since v0.8.214 it was refused with "send the message again", from `onlybash msg` and from the agent. (card #532)
- When a message reached a subagent while it gave its answer, the conversation got only the reply to the message. It gets both. (card #519)

## [0.8.215] - 2026-12-29

### Security

- **Approving, trusting, installing plugins, signing in and deleting for good ask who is speaking**, and refuse a program that the agent started. This also holds for the screens `/hooks`, `/mcp` and `/plugin`. On macOS, and on Windows without a running daemon, only the environment counts. (card #521)

### Added

- Browser UI: a search over all conversations; a conversation's name, model and effort, to see and to change, and what it cost; the plan and the task list beside the answer. (card #524)
- The deployment guide says how much one server carries and what to set. (card #514)
- German: the model's questions, the plan beside the conversation. (cards #496, #520)

### Changed

- **Servers on PostgreSQL ask the database about a third as often for each turn**, so hundreds of conversations at once start sooner, most of all when the database is far away. Stops and the renewal of leases have connections of their own. (card #514)

### Fixed

- **Tokens that are cached for an hour are counted at what they cost**, twice the price of input and not 1.25 times, so `--max-budget-usd` holds. The cache of five minutes was right. (card #526)
- `onlybash run --json "…"` prints JSON again; the flag was sent to the model as part of the prompt. (card #522)
- `/terminal-setup` shows its lines for tmux so that they can be copied, `--help` works after `web link` and `completion bash`, and completion knows `auto-mode` and `import claude`. (card #522)
- **Replies cut after 400 tokens**: when a provider refused a request as too large and named no limit, the number in "HTTP 400" was taken for the model's limit until the daemon ended. (card #520)
- **Turns no longer stay "running" for ever when PostgreSQL is away for a moment.** They wait for up to five minutes and go on, and what they spent is not lost. (card #514)
- `onlybash import codex` no longer hangs on a prompt with a very long word in it, such as a picture. (card #521)
- `/fork` says that git is slow in this folder, instead of blaming the daemon. (card #525)

### What scripts will notice

- A server that is behind with starting turns refuses new prompts at once with 503 and `Retry-After`. Commands such as `onlybash -p` try again for up to five minutes and say so. (card #514)

## [0.8.214] - 2026-12-29

### Added

- **`--channels`** lets MCP servers that you name send messages into the conversation, from a chat or a webhook. You see each one; it gives no permission. `channelsEnabled` and `allowedChannelPlugins` in the managed settings limit them. (card #515)
- `sandbox.excludedCommands`: commands that do not work in a sandbox, such as Docker, may stay out of it. Only your own and the managed settings count, never a repository's, and the permission rules go on. (card #518)
- `/tasks` has the cost of each agent. (card #519)
- German: numbers, dates, money and `/schedule`. (card #496)

### Changed

- **Agents wait together for a rate limit and come back in turn**, instead of all at the same moment. The row of an agent says that it waits. (card #519)
- **`/usage` and the status line count what subagents cost.** They showed the cost of the turns alone. The line "Session" still leaves out each agent's last reply; "All conversations" and `onlybash usage` are right. (card #519)
- `x` on an agent also stops what that agent started. (card #519)
- What the agent planned after a question in the same reply no longer runs; it decides again with your answer. (card #518)

### Fixed

- **The work of a nested subagent could be deleted** when it had a git worktree of its own inside that of another agent that had changed nothing. Worktrees are now beside each other, and one that holds others is never removed. (card #519)
- **`onlybash -p` could end while its subagents were still at work**, and a nested agent could answer before its own agents were done. (card #519)
- A finished subagent that is written to again has its worktree back, and its answer comes to the one who wrote. (card #519)
- All agents that a short turn starts are shown, also those that begin after the turn. (card #519)
- When git can make no worktree, the agent's answer says that it worked in your folder. (card #519)
- A background agent is no longer cut off after an hour. A message to a name that several agents have is refused, with a list of them. (card #519)
- A budget that is used up ends its subagents at once, also in the middle of a command. (card #520)
- Hooks with `args` work on Windows, with the Bash of Git for Windows. A long temporary folder no longer keeps other agents from a session. (card #519)
- A computer that is reached over SSH switches to its updated OnlyBash when it is idle. It stayed with the old one while another computer was connected. (card #508)
- `/permissions` shows a long folder whole, on lines that fit. (card #520)
- The copies of a conversation that answer `/btw` and `/recap` are deleted afterwards. (card #518)
- Letters typed fast over the list of `/rewind` arrive in order; `US$1` in a skill stays as written. (card #518)

## [0.8.213] - 2026-12-29

### Added

- **`--restricted`** (`ONLYBASH_RESTRICTED=1`) holds a conversation to a short list of tools inside the working folders, for work on files that you do not trust. Commands only with the sandbox, and only when `--tools` names them. It does not confine what a command may read. (card #515)
- `--plugin-url` takes a plugin from an address for one conversation. You see what is in it and are asked; the yes holds for exactly these files. (card #515)
- Plugins may bring MCP servers as bundles (`.mcpb`, `.dxt`). (card #515)
- **Hooks of the type `agent`**: a subagent looks into the matter with tools before it says yes or no. Tried with a stand-in model only. (card #515)
- `customHeadersHelper`: a command from your own settings gives the headers for the model's requests, for a gateway with short-lived tokens. (card #518)
- `/help` begins with how to stop, go back, see the cost and find a conversation, and scrolls in a small window. (card #510)
- German: the answers of small commands and screen reader mode. (card #496)

### Changed

- **A remote MCP server that is lost is tried again for up to a day**, at most five minutes apart; `/mcp` shows it, and disabling the server stops it. (card #520)
- `onlybash plugin update` shows plugins with hooks once more for your approval, as OnlyBash now runs a kind of hook that it left out before. Until then they go on as you approved them. (card #515)

### Fixed

- A refused call to an MCP server no longer ends the other calls to it. (card #520)
- `onlybash --continue` in a folder without a conversation says how to find those of other folders. (card #510)
- After `go install ...@latest` the program knows its version. (card #510)

### What scripts will notice

- **`onlybash -p` waits for background commands** that its conversation started, for up to 30 minutes, 10 with one prompt as text, and answers again with their outcome. `-p "start the dev server"` used to end at once and leave the server running. (card #520)
- A managed hook that gave no answer is a warning on stderr. (card #520)
- `system/init` names the built-in commands that work with `-p`; a failed `result` has `api_error_status`; `permission_denials` has those of subagents too. (card #520)

## [0.8.212] - 2026-12-29

### Security

- Auto mode no longer takes a program for the project's own when the call fetches it from another place. (card #517)
- `PreToolUse` hooks on `Edit` and `Write` hear of a link's target. With such hooks, a command that names more than 50 files is refused. (card #517)
- Goal-max keeps your flags and mode when a program of the agent wrote to the conversation. (card #517)
- `/import claude` shows all permission rules of a repository that would go into your own file, not only the first five. (card #517)
- `onlybash status` and the lists of goal-max show no control characters from titles and commands. (card #517)

### Added

- `ONLYBASH_MCP_ALLOWLIST_ENV=1` gives MCP servers only the basic variables and their own `env`, instead of all variables of your terminal. (card #517)
- German: goals, goal-max, `/rewind`, `/export`, `/diff`, `/theme`, `/sandbox`, `/effort`, `/copy`, `/btw`, the transcript and more. (card #496)
- `/workflows` shows an agent's tool calls and its list. `/skill-doctor` names plugins none of whose skills ran in the last 30 days. (card #520)

### Changed

- **`/plan` leaves the permission mode alone** in a window of 110 columns or more, where the plan stands beside the conversation, as in Claude Code: the agent is asked for a plan first and may do meanwhile what the mode allows. `Shift+Tab` turns on plan mode, in which nothing is changed. In a narrower window `/plan` turns it on as before. (card #520)

### Fixed

- **`onlybash attach` no longer crashes at its start**, as it did since v0.8.209. `onlybash agents` had the same fault in it. (card #508)
- A conversation could look idle for a moment between the end of a turn and the messages that waited for it. (card #520)
- A slow git no longer leaves the status line empty. (card #520)
- A turn waits for a skill that runs apart (`context: fork`) while an earlier use of it still works. (card #520)

### What scripts will notice

- An `Idempotency-Key` that was used for another text, agent or conversation is refused with 409. (card #517)

## [0.8.211] - 2026-12-29

### Security

- **On Windows without Git for Windows**, a permission rule could take a line for one command where `cmd.exe` ran two. Rules now read a line as `cmd.exe` does. (card #516)

### Added

- **Without Git for Windows, OnlyBash says so** at the start and in `onlybash doctor`, with what to install. docs/windows.md says how to install and remove OnlyBash there, which shell runs what, and what does not work. Every change is now walked through on a real Windows in CI. (card #516)
- An agent's file takes `autoCompactWindow` and `experimental.cacheTtl`. (card #515)

### Changed

- A mouse wheel that is turned fast goes up to three times as far. `wheelScrollAccelerationEnabled: false` turns that off. (card #515)
- The README begins with one command and answers what one asks first: stop, go back, cost, continue, another model. (card #510)

### Fixed

- On Windows, commands no longer run in `C:\Windows` when the project is in a network folder and Git is not installed: they are refused, with the reason. (card #516)
- `/copy` keeps umlauts and other characters on Windows and in WSL, and files with Windows line ends keep them when the agent edits with `sed`. (card #516)
- **A schedule for one time waits for its provider.** If the provider is away when it is due, it is tried again for a day, unless its run had already used a tool. On Windows schedules follow a new time zone without a restart. (card #516)
- A new conversation no longer starts with an embedding, speech or image model because the provider lists it first. (card #510)
- A message to a session on another computer, from the agent or with `onlybash msg`, is sent again when its answer is lost, and counts once. (card #508)

## [0.8.210] - 2026-12-29

### Security

- `onlybash config get`, `mcp list`, `mcp get` and messages about failing MCP servers no longer show headers, tokens or other credentials. `onlybash purge` also deletes the debug logs that tell of a deleted conversation, and a key in the first prompt no longer becomes the conversation's name. SECURITY.md says where each of your keys is kept and sent, and the guide what to do when a secret got into a conversation. (card #511)
- A stricter permission mode, not only plan mode, holds at once for subagents already at work. A message to a session at work on another computer joins its turn only when that session's mode is no looser than the sender's. (card #511)
- On Windows, commands, hooks and MCP servers end with their daemon, and ctrl+c ends all that a command started. (card #516)
- Sandbox: when another program replaces a protected file while a command runs, the conversation says that its cover is gone. The guide has a table of what is confined and what is not; hooks are not. (card #512)

### Added

- **The plan stands beside the conversation** in a window of 110 columns or more, and takes comments on its lines, which go to the agent as one answer. `→` opens it in a narrower one, `ctrl+g` changes it in your editor. (card #509)
- **`/insights`** writes a report on how you work with OnlyBash, and **`/team-onboarding`** a guide for others in this project. Both ask first and say what goes to the model: shortened prompts and counts, no answers, output or files. (card #515)
- `/run-skill-generator` gets the app to run in a clean copy and writes down what worked. (card #515)
- German: the agents hub, background work, workflows, `/resume`, MCP, plugins, skills, hooks, memory and the model picker. (card #496)
- `defaultShell` chooses what runs `!` commands; `showThinkingSummaries` shows a summary of an Anthropic model's thinking with ctrl+o. (card #515)
- Skills and commands may have names in any alphabet, such as `/prüfen`. (card #509)
- `MessageDisplay` hooks change how an answer looks, in the terminal, with `-p` and in the browser UI. The model and the transcript keep the original. (card #512)
- `Notification` hooks hear of a sign-in (`auth_success`, `auth_storage_failure`). (card #509)

### Changed

- A lost connection to a remote MCP server is made again in the background, up to five times. (card #509)
- **The first question, "How do you want to sign in?", offers what is there:** a local Ollama or LM Studio that runs, the keys in your environment, and a list of all other providers. A key that the provider refuses is asked for again instead of being stored. (card #510)
- The installer names an older `onlybash` that would be started instead of the new one, says before the download when the folder cannot be written, and ends with one thing to do. (card #510)
- On Windows without Git's Bash, `!` uses PowerShell instead of cmd.exe. (card #515)

### Fixed

- On Windows, commands of the agent no longer open windows of their own. (card #516)
- In a conversation on another computer, an MCP sign-in no longer signs in here: the question names the command to run there. A pasted picture and a dropped file say that they are on this computer. (card #508)
- The model hears which tools of an MCP server it does not get, so that it can say why. (card #509)
- On Windows, settings and other files are read again when another process is just replacing them. A second summary made at the same moment no longer drops messages. (card #512)
- "Commands run without the sandbox" is said once, not twice. (card #512)

## [0.8.209] - 2026-12-29

### Security

- What a host, an MCP server, a provider, a marketplace, a page or a hook sends has a limit, so that none can fill this computer's memory. The guide lists them. (card #508)
- When the daemon is killed, its commands end with it (macOS, Linux). They went on before, with nobody who could stop them. The conversation says which background commands and workflows were lost. (card #505)

### Added

- **`/import claude` and `onlybash import claude`** bring over settings, permission rules, hooks, MCP servers, keys and memory from Claude Code. Hooks and servers wait for your approval, and what does not come over is named with the reason. (card #504)
- **`onlybash status`** lists what runs and what waits in all projects: questions, turns, goals, goal-max, background commands, workflows and schedules, with the command that goes on with each. (card #505)
- **Browser UI:** "Changes" shows the files that a conversation changed, with their diff; files that may hold secrets are only named. Pictures can go with a message, drawn anew first, so the place where they were taken is not sent. A new conversation can begin in a folder where you had one in a terminal, in manual mode or a narrower one; off until `webUINewConversations: true`. A phone vibrates shortly when a question waits and the page is open. (card #507)
- A program that runs `onlybash -p` with stream-json input and `--permission-prompts host` gets permission prompts and the agent's questions, answers them, and can interrupt a turn. No answer in ten minutes means no. docs/programs.md says what programs can read and what may change in which version, with examples in Python and TypeScript. (card #506)
- `onlybash auto-mode` shows the rules of auto mode, has the model review yours, and goes back to the built-in ones. (card #503)
- `onlybash purge --all`, and `onlybash purge` without a folder lists the projects to pick from. (card #504)
- `/scroll-speed` sets how far the mouse wheel goes, and `/plan open` opens the last plan. (cards #503, #504)
- `onlybash doctor` says of each other computer whether it answers, its version and what to do. (card #508)
- `ONLYBASH_DB_CONNECTIONS`: how many connections a server opens to PostgreSQL, 16 unless set. All servers together must fit into the database's `max_connections`. (card #500)

### Changed

- **Goal-max waits for a provider that is away** and says until when, instead of spending its attempts within seconds; also after a restart. A refused key, no credit or a missing model pauses it with the provider's words. `/goal` tries again by itself after 30 seconds, 2 and 5 minutes. (card #505)
- A changed `keybindings.json` counts at the next key. `modelSettings.MODEL.autoCompactWindow` counts, and `/autocompact` saves the window for the model in use. (card #504)
- Hooks on `Edit` and `Write` run for the files that a command changed, too; before a command they are asked about the files it names, and can refuse it. (card #504)
- The first words of an answer appear without waiting for the next batch. (card #499)

### Fixed

- A `/goal` whose terminal was closed or killed goes on in the terminal that opens the conversation next. A goal-max question that was open when the daemon stopped is asked again. (card #505)
- An outage of the provider no longer pauses a schedule for good, and schedules follow the computer's time zone and a clock that is set back (macOS, Linux). (card #505)
- When the way to another computer breaks, a prompt or an answer is sent again until it arrives and counts once. The same holds for `spawn_session` and `send_message`, and for a prompt to a server. (cards #498, #500)
- `onlybash -p` with JSON output ends with a whole result line also after half a line, a line that is too long, or a start that failed. A turn no longer goes on when its reader has gone. (card #506)
- Sandbox: a command no longer fails when one of the protected files is replaced as it starts. (card #503)
- `/restart` finds a new version behind a link, and `onlybash config set env.NAME` takes numbers. (card #503)
- A task's event stream says how the task ended before it closes, and the daemon no longer keeps every checkpoint in memory. (card #500)

### What scripts will notice

- The last line of a turn on the screen has `· done 18:05`. `InstructionsLoaded` hooks also run after a compaction, with `load_reason: compact`. (card #504)
- Every message of `-p` with stream-json has a `result`; a line that is not JSON ends the run with one and exit code 1; when the reader closes stdout, the turn stops (exit code 141 on Linux). The turn of an `onlybash -p` that was killed ends after a minute. (card #506)
- Tasks in the API and in `--json` output have `idempotency_key` when the request brought one. (card #500)
- `purge` without a folder asks in a terminal; without one it is a usage error as before. (card #504)

## [0.8.208] - 2026-12-29

### Security

- **A program of the agent that hides from the daemon does not pass for you any more.** Since v0.8.206 it could not approve or loosen anything openly, but one built to hide still could, on Linux. A sender on this computer that cannot be made out is now refused while anything the agent started runs. Over a hand-made SSH tunnel, forward the socket `~/.onlybash/daemon/api.sock` in place of the port; hosts added with `onlybash remote add` do it by themselves once both sides have this version. (card #497)
- What a host, a schedule or a message brings in is shown first and approved once, never "for later". (card #497)
- A message from the agent cannot reach a session with a looser permission mode without your approval, and subagents already at work follow a switch to plan mode. (card #497)
- A conversation in `dontAsk` mode keeps it when it is continued with `-p --resume`; it went on in auto mode before. (card #501)
- A stricter permission mode, a stop and new deny rules hold when the database cannot save them. (card #500)
- In a conversation on another computer, `!` no longer runs a command on this one, and `/memory` no longer opens this computer's files. A redirect from a host is not followed. (card #498)
- Browser UI: "Sign out" said that it had worked when it had not. It now says so and offers to try again. (card #494)
- Subagents of a conversation in plan mode follow its rules: they may run tests and builds that the judge allows, and change nothing. (card #491)

### Added

- **The interface in German** (`"interfaceLanguage": "de"`, or `auto`): the prompt, notices, commands, shortcuts, settings, status and permissions. The rest follows; English stays the default. (card #496)
- **OpenAI and xAI use the Responses API.** Newer OpenAI models take no tools by way of Chat Completions, so turns with them failed. Gateways stay on Chat Completions; `"api": "responses"` and `"api": "openai"` choose. (card #502)
- Models that take no tools are marked in `/model` and reported by `onlybash doctor`, where the provider's list says so. (card #502)
- `onlybash doctor`, `/sandbox` and the start say what to set where there is no sandbox. The guide says where it works, with an AppArmor profile for Ubuntu 24.04, which needs one. `--settings` may close the hosts of a sandbox that is on. (card #503)

### Changed

- **An update holds up nothing any more.** A question that nobody answered blocked every other conversation and schedule for up to 30 minutes after an update. Background shells may finish under the old daemon; `ONLYBASH_HANDOVER_MAX_WAIT` sets for how long. (card #501)
- The prompt is free as soon as the answer is whole, and the project's files are not listed again after every Enter. (card #499)
- Auto mode knows whether `npx`, `uvx` and the like run the project's own program or fetch one, and allows the first. (card #504)

### Fixed

- First start: after signing in to a provider other than Anthropic, the conversation opens. Since v0.8.205 it ended with "anthropic has no API key", and only the second start worked. (card #510)
- **Every built-in provider was checked against its documentation.** Repaired: Mistral's thinking and call ids, reasoning sent back to OpenRouter, Moonshot, Together, Fireworks and Cerebras, the output limit for Mistral, DeepSeek, Together and LM Studio, errors inside an answer, reset times, and Command Code's Claude models. xAI, Together, OpenCode and DeepSeek have their new addresses. See docs/providers.md. (card #502)
- `onlybash update` can run again while older programs still run on Windows, a slow download only ends after 60 seconds of silence, and install.sh keeps links. (card #501)
- A conversation on another computer survives an update there, and going back to an older version keeps settings and fields it does not know. (card #501)
- Browser UI: the page could stay blank when a file was slow; a message could be carried out twice when `onlybash web` was stopped; on Windows a browser could be signed out by itself. (card #494)

## [0.8.207] - 2026-12-29

### Security
- Unpacking, copying or downloading files over your home folder or OnlyBash's own asks when it could replace what you approved. (card #497)
- **The sandbox no longer lets commands run open when it fails for a moment.** With `sandbox.enabled` and without `failIfUnavailable: true`, one failed test at the start of a turn was enough for that, and only the daemon's log said so. Now it is tried again and then refuses the commands. They run without a sandbox only on a computer that has none, and the conversation, `doctor` and `/sandbox` say so. (card #503)
- **A session that the agent starts (`spawn_session`) is never in a looser mode than the conversation that starts it.** The agent could name any mode, and nobody was asked. Now manual mode asks, auto mode's judge looks at it, plan mode plans; `allow`, `ask` and `deny` rules for `spawn_session` hold, and restrictions by flags go along. (card #497)

### Added
- **Amazon Bedrock, Google Cloud (Vertex AI) and Microsoft Foundry** for Anthropic's models, with the sign-ins that you have there: AWS profiles, roles, SSO or a Bedrock key; gcloud's sign-in, a service account or workload identity; `az login` or a key. `/model` lists what the cloud reports; `awsAuthRefresh` and `gcpAuthRefresh` sign in again. `azure` takes your resource's address, on the v1 API or a dated `api-version`. **None was tried with a real account yet.** (#46, card #492)
- `/theme` makes and changes themes with a live preview. (card #491)
- `/restart` (also `/update`) starts OnlyBash again on the same conversation, with a newly installed version if there is one; `/notifications` lists what waits for you and the last short notices. (card #495)
- Shift+Enter breaks the line in terminals that can report it, Alt+Enter and `\` before Enter everywhere. `/terminal-setup` adds the key to VS Code, Cursor, Windsurf, Zed or Alacritty. (card #495)
- `spellcheck` underlines words of the prompt that aspell, hunspell or ispell does not know. (card #495)
- `onlybash update` follows `autoUpdatesChannel` (`latest`, or `stable`: at least a week old) and never goes below `minimumVersion` or `requiredMinimumVersion`. (card #495)
- `sandbox.credentials.files` and `envVars` hide files and variables from commands in the sandbox. `strictPluginOnlyCustomization` lets administrators allow skills, agents, hooks and MCP servers from plugins only. (card #495)
- `alwaysThinkingEnabled: false` or `MAX_THINKING_TOKENS=0` turns thinking off where the model can do without it; `MAX_STRUCTURED_OUTPUT_RETRIES` and `enableWorkflows`. (card #495)
- `--plugin-dir` takes `.zip` archives or a folder with several plugins, and the status line gets `agent.name`. (card #491)
- `onlybash doctor` shows what takes how much room on the disk. (card #493)

### Changed
- `onlybash auth status` prints JSON and exits with 1 when the provider in use cannot be used, as Claude Code's does; `--text` prints the table as before. (card #491)
- stream-json has more lines: the tasks and tool calls of subagents, with `parent_tool_use_id`. (card #491)

### Fixed
- **A damaged list of conversations no longer stops OnlyBash or empties the list.** The next start rebuilds it from what can be read, a last good copy and the conversations' folders, keeps the damaged file, and says once what came back. Schedules and workflow runs come back paused, and no conversation in bypass mode. Not for lists in PostgreSQL. (card #493)
- **Gemini: tool calls keep the signature that Gemini 3 and later require**, and calls made at once are no longer joined into one. Not tried with a real key. (card #492)
- **Nothing in `~/.onlybash` grows without end:** the daemon's log stays below about 10 MB plus one older part, and what killed processes left behind is removed. Conversations stay. (card #493)
- A conversation whose deletion was cut short by a crash is deleted completely at the next start. (card #493)
- The run times and the order of background commands and workflows are right when the computer's clock is set in between. (card #493)
- Enter runs the marked command of the `/` menu; `/init` names `/import`; `/stop` works in the agents hub. (card #491)
- On Linux, a terminal with a lower `ulimit -Hq` than the daemon is told that OnlyBash takes it for a program, and how to end that; since v0.8.206. (card #497)
- A prompt starts faster again: the check of who is calling, new in v0.8.206, cost 100 ms and more on a busy computer. It is made once for each connection, and cheaper. (card #497)

## [0.8.206] - 2026-12-29

### Security
- **What a program sends that the agent, a hook or an MCP server started is no longer your word.** It could say in your conversation what auto mode's judge then read as typed by you. The judge now gets it apart from your words, as text that authorizes nothing. (card #497)
- **Such a program decides nothing in your conversations.** It could answer a permission question, choose a looser mode or change a goal when it ran outside the sandbox. All this is refused now, as are new schedules and "don't ask again". Scripts that start OnlyBash go on working, in conversations of their own with any mode, in yours with your mode or a stricter one. (card #497)
- On Linux and Windows the daemon finds out by itself who is calling. On macOS this rests on a variable that such a program can remove. SECURITY.md names the limits; the sandbox closes them. (card #497)

## [0.8.205] - 2026-12-28

### Security
- **Changes to what you approved always ask you**, except in bypass mode: hooks, MCP servers, trusted folders and the browsers that are signed in. Allow rules, hooks, skills, `acceptEdits`, auto mode and earlier answers no longer let them through; before, a broad allow rule such as `Bash` did. (card #484)
- `onlybash hooks approve`, `onlybash trust` and the other commands that only you may give now also refuse in hooks and MCP servers. (card #485)
- SECURITY.md says what counts as your yes and what does not, with the limits that remain. (card #485)

### Added
- **OnlyBash in the browser: `onlybash web`** (issue #50). Off until you start it; each device signs in once with a one-time address, and any address but this machine's needs TLS. Read conversations live, send, stop and answer questions, also on a phone; it goes on after a lost connection. `onlybash web link` and `web devices`, the setting `disableWebUI`, a line in `onlybash doctor`. (card #484)
- **Only listed hosts:** `sandbox.network.strictAllowlist` and, in managed settings, `allowManagedDomainsOnly` close every host that is not listed, without a question. Without a sandbox no command runs then, unless `failIfUnavailable: false` is written. (card #488)
- The first start with no model provider asks how to sign in and goes on into the conversation; esc leaves. (card #486)
- API: `scope` for control keys; `?stays=true` and `&from=` on `POST /v1/sessions/{id}/messages`, and `POST /v1/sessions/{id}/messages/leave`. (cards #484, #486)

### Fixed
- **A message that arrives while a permission question is open is no longer lost after a "no"**: it starts the next turn. The same holds for another agent's message, for `/background PROMPT` and for what was typed in a terminal that has left. (card #486)
- Two clients that answer the same question at once: the first counts, the second is told so. (card #484)
- A "no" asks once what to do instead, and counts as declined, not failed. (card #486)
- A damaged PNG is refused with the reason, and a picture that the provider cannot process is taken out so that the turn goes on. (card #490)
- `--no-session-persistence` and deleting a conversation clear its text from the state file at once. (card #490)
- A workflow run can be paused or resumed while it is still starting or being taken over. (card #490)
- `/list-agents` (`/peers`) shows what was asked last for conversations without a name. (card #490)
- A code block whose first line holds `|` is no longer drawn as a table, and a streamed answer no longer jumps down a line when it is whole. (cards #480, #486)
- The prompt keeps its cursor with `NO_COLOR`, `?` leaves it in view in a low window, and compaction keeps its name on the working line. (card #486)
- Clients that watch a task no longer ask PostgreSQL for each event. (card #481)

## [0.8.204] - 2026-12-28

### Added
- **Plan mode can run tests, builds and other commands that are not known to change files.** Auto mode's judge looks at them, and at the recipe or script behind `make X` or `npm run X`; without auto mode, or with `useAutoModeDuringPlan: false`, you are asked. Edits, `git commit`, `rm`, installs and the like stay refused, and an earlier "don't ask again" for a program that runs any code does not count. Files made by a test or a build can still appear. (card #487)
- `/stats` shows your active days, streaks, the most active day and the models you use most. (card #488)
- Wide tables go sideways with the mouse; `ONLYBASH_HORIZONTAL_SCROLL=0` wraps their cells as before. (card #488)
- `onlybash daemon status`, `stop` and `logs`. `--resume` takes the UUID of `--session-id`. (card #477)

### Changed
- **An answer that the output limit, a content filter or a refusal cut short ends the turn with an error that says what to do**, also with `-p`; before, it counted as a success. (card #477)
- **The daemon no longer writes every conversation at each new turn.** Once the list is larger than 1 MiB, only what changed is saved. OnlyBash v0.8.165 and later refuse the list of a newer daemon that was killed, instead of losing its last changes: start and stop the newer version once to go back. (card #481)

### Fixed
- **Only one daemon works in a home folder.** One that is slow to answer is waited for, up to 20 seconds; before, it got a second one beside it, and conversations could vanish from the list. A deleted or damaged `daemon.lock` or `control.key` comes back by itself. (card #479)
- `/compact` waits the five minutes it means to, not one. (card #486)
- A command over 128 KiB, such as a long file written with a heredoc, runs on Linux. (card #477)
- What an asynchronous `SessionStart` hook says reaches the model once. (card #490)
- `↑` takes a queued command back alone; `--disable-slash-commands` runs no skill at the start of a prompt; `onlybash -p` that is stopped while it waits for background work prints the answer it has. (card #477)

## [0.8.203] - 2026-12-28

### Added
- **`--exclude-dynamic-system-prompt-sections`** puts what belongs to you, the folder and the computer into the first message, so that the runs of many people share one system prompt and the provider's cache of it. (card #488)
- `/skills` lists the bundled skills in a closed group at the end, where you can switch them like your own. (card #487)
- `/proactive` is another name of `/loop`, and `Ctrl+X D` takes the note about a blocked command away. (card #487)

### Changed
- **`onlybash stop` and `restart` refuse while conversations could not be saved**, as with a full disk, and say what to do; before, those conversations were gone. `--force` does it all the same. `onlybash status` has a line `unsaved`. (card #479)
- Many conversations that start together wait less for each other. (card #481)
- No command asks the terminal for its colours as it starts; on a terminal that never answers, each command took five seconds. (card #488)

### Fixed
- **A conversation whose file was damaged, as by a power cut, opens again.** What can be read stays, prompts and answers come from the list of turns, and the damaged file is kept beside it. (card #479)
- **An `onlybash` of another version that the agent or a hook runs inside a turn** no longer waits for a daemon that itself waits for that turn, up to 30 minutes; since v0.8.139. (card #485)
- `/subtask` works directly after `/branch` and `--fork-session`. (card #487)
- The screen stays whole with odd characters, tabs in the output of commands and very small windows, and the keys answer sooner after the window of a very long conversation changed its size. (card #480)
- A click on odd text on the screen can no longer count as a click on an open question. (card #480)
- A clock that is set during a turn, as when a laptop wakes up, no longer uses up the turn's time limit. (card #479)
- Schedules go on when the computer gets another name; they were neither listed nor run, without a word. A home copied to a second computer runs its schedules there too. (card #489)
- Several servers that start at once on one PostgreSQL database all start. (card #489)
- `onlybash update` and the installer say what went wrong and what to do, and that nothing was changed. The installer works as root in a container without root rights. (card #489)
- `/rewind` says in a sentence why files cannot be put back, and a damaged list of snapshots no longer stops new ones. (card #479)

## [0.8.202] - 2026-12-28

### Added
- **What a command changed in your files stands under it**, also outside Git: 20 lines, up to 200 with `Ctrl+O`. On in auto and bypass mode; `bashEditDiffEnabled` turns it on everywhere, or off. `PostToolUse` hooks get it as `tool_response.bashEditDiff`. (card #483)
- **`-p "/model NAME"`**, `/effort`, `/rename`, `/mcp` and `/config key=value` work without a request to a model; other commands of the terminal say that they do nothing there. (card #477)
- `/usage` says how the prompt cache does: misses, rebuilds after a compaction, warm or cold. It shows the same model at two providers as two lines. (cards #477, #483)
- After a compaction the model is told which five files changed last. Automatic compaction that does not help stops after three times in a row and says what to do. (card #483)
- Rules with `paths` of folders above the project load with the files they are for. (card #483)
- The README says how to write a skill and how to remove OnlyBash, and the examples of the documentation are run in CI. `--help` works after every subcommand. (card #478)

### Changed
- **An MCP server that is slow or hangs no longer holds up a conversation.** A prompt in the terminal waits at most 5 seconds for it (`MCP_CONNECT_TIMEOUT_MS`), and its tools join as soon as they are there; before, one such server cost half a minute. `-p` waits as before. (card #471)
- **`onlybash -p` stops waiting for subagents and workflows 10 minutes after its last answer**, as Claude Code does, and names what it stopped. `ONLYBASH_PRINT_BG_WAIT_CEILING_MS` sets the time, 0 for no limit. (card #477)
- The daemon answers sooner after its start, and the model reads the prompt while the project's files are saved for `/rewind`. Tool calls wait until they are. (card #471)

### Fixed
- **What you saw of an answer stays in the conversation when the daemon is killed.** Before, the part since the last tool call was gone. (card #479)
- The daemon kept the whole last request of every turn in memory for up to an hour: after 200 turns it now takes 50 MB, not 186. (card #471)
- A command with more than 64 KB of output no longer counts as failed for the model. (card #483)
- `/export` and the transcript view say what was cut, and where the whole output is. (card #483)
- An MCP tool whose schema the OpenAI protocol refuses no longer stops every request. (card #483)
- The screen stays whole in very small windows, with very long answers and with odd characters. (card #480)
- `Esc` ends an MCP call that waits for its server to connect, and does not mark the server as failed. (card #471)
- `--setting-sources` without `project` leaves out the project's skills, commands and workflows too, and without `user` your own. (card #478)
- `onlybash config unset --help` shows the help; it took `--help` for a name and rewrote the settings file. (card #478)
- The container image can run a task. (card #478)

### Security
- A hook that says yes to everything can no longer let the agent change what only you can approve, such as the list of approved hooks. This was possible since v0.8.141, with a hook that you had approved yourself. (card #485)
- What a hook allows for a conversation ends when the conversation goes on in another folder. (card #485)

## [0.8.201] - 2026-12-28

### Added
- **A sign-in for MCP servers with a client of your own:** `onlybash mcp add --client-id ID --client-secret --callback-port PORT`; `callbackPort` and `authServerMetadataUrl` in the entry's `oauth`. The secret is asked for or taken from `MCP_CLIENT_SECRET`, never from the command line, and kept with the tokens. (card #465)
- **Folders of `--add-dir` and `/add-dir` bring their skills, commands and agents**, with the folder's name before a name that is taken (`/cli:verify`). Hooks, MCP servers and commands of such a folder need your yes. (card #466)
- Skills, commands and agents from the administrator, beside the managed settings. Only files that nobody but an administrator can write count. (card #466)
- **Hooks can do more.** `PermissionRequest` can change the call (`updatedInput`) and the permissions (`updatedPermissions`), and the conversation shows what was changed; no hook can turn on bypass mode or write the settings that a project shares. New fields: `mcp_server`, `permission_suggestions`, `background_tasks`, `session_crons`, `agent_transcript_path`, `session_title`; `updatedMCPToolOutput` and `sessionTitle` in answers. (card #468)
- **`-p`: a `PreToolUse` hook can put a call off** with `"permissionDecision": "defer"`. The run ends with `tool_deferred`, and `-p --resume ID` makes the call. (card #468)
- **`sandbox.filesystem.ask`** closes paths to commands in the sandbox until you allow them (Linux). (card #467)
- **Which conversations cost most**, in `/usage` and `onlybash usage`; `p` or `--project DIR` counts one project alone. (card #470)
- **Compaction while you are away:** with the one-hour cache, a conversation of 200,000 tokens or more is made shorter before its cache ends. `idleCompaction: false` turns it off, `ONLYBASH_IDLE_COMPACT_MIN_TOKENS` sets the size. (card #473)
- `spinnerTipsOverride` for tips of your own, `footerLinksRegexes` for links in the footer, `externalEditorContext` for the last answer in your editor. (card #473)
- Notifications name the conversation and begin the answer; `showNotificationPreviews: false` leaves both out. Terminals that know OSC 7501 are told whether the conversation works, waits or is done. (card #464)
- Themes `dark-contrast` and `light-contrast`; the gray text in an empty prompt is readable in every theme. (card #472)
- Paths in the lines of tool calls open the file. The agent hub, `/effort` and `/autocompact` take clicks. (card #472)
- Numbers in variables can be written `64_000` or `64e3`, and `onlybash doctor` names those that are no numbers. `ONLYBASH_MAX_TOOL_USE_CONCURRENCY` limits calls side by side. (card #467)

### Changed
- **`env` in the settings wins over the shell**, and the administrator's file over both, as in Claude Code: `ANTHROPIC_MODEL=x onlybash` has no effect while `env` sets it. A project's shared file replaces nothing. `onlybash config check` names such variables. (card #467)
- **What subagents spend counts for the budget of the turn that started them.** `--max-budget-usd` with `stream-json` input covers all messages. A budget that is used up says how to go on. (card #470)
- **A command that fails fires `PostToolUseFailure`, not `PostToolUse`**, as in Claude Code. Exit code 1 of `grep`, `diff`, `find` or `test` is no failure. (card #468)
- An answer may take 10 minutes to begin (`API_TIMEOUT_MS`; 0: no limit), and subagents nest 3 deep, as in Claude Code. (card #467)
- MCP tools that only read, as their server says, run side by side. When a connection breaks, such a call is made once more; for any other the agent hears that it may have been done. (card #468)

### Fixed
- A terminal that closes just as a turn ends no longer leaves the daemon using a whole processor. (card #481)
- The output of a `!` command that ends while the agent works reaches the model, once. (card #473)
- Auto mode no longer refuses to write a new file of the project because it might replace one. (card #469)
- The warning at 80% of a budget comes for subagents, workflows and `/compact` too, and answers that broke off are counted. An unknown price is called unknown, not `$0.0000`. (card #470)
- `/export` says that an answer broke off or that another model took over. The log says why a `Notification` hook failed. (card #464)

### Security
- Auto mode's judge sees the newest calls whole: it let through some long files whose hidden end did harm, and refused harmless ones. It also no longer takes a subagent for an agent without approvals. (card #476)
- In auto mode only what you wrote counts as your word: no longer the output of a `!` command, the reason of a `/goal` check or the logs of `/debug`. (card #476)
- A stored sign-in or client secret of an MCP server is no longer sent to another server that has the same name. (card #465)

## [0.8.200] - 2026-12-28

### Added
- **Click into the prompt, on options and on cut results.** A click moves the cursor, chooses a row of a menu, a question or a list, and opens or closes a result that is cut. A click obeys the same pause as a key; where the terminal does not tell when its window comes to the front, a question that approves something needs a second click. (card #455)
- **`Up` takes back everything that waits.** All queued messages and commands come back into the prompt, one on each line, ahead of your draft, including those that the running turn has not read yet. Messages you sent are gray until the model starts on them. API: `DELETE /v1/sessions/{id}/messages`. (card #453)
- **`Ctrl+R` shows your earlier prompts as a list with a preview.** `Ctrl+S` in it changes between this project, all projects and this conversation. Pasted text comes back with the prompt. (card #454)
- **The list of conversations (`/resume`, `onlybash --resume`)** shows the end of a conversation with `Space` and gives it a name with `Ctrl+R`. `Ctrl+A` lists all projects, `Ctrl+W` all worktrees of the repository, `Ctrl+B` only this branch. Each row says the age, branch and size. A conversation of another worktree opens there; for one of another project you get the command on your clipboard. `Esc` first ends a search, then closes the list. API: `POST /v1/sessions/details`. (card #454)
- **`Ctrl+G` opens a plan in your editor before you approve it**, and what you saved is what is approved. With `showClearContextOnPlanAccept` a first answer carries the plan out in a new conversation that starts with nothing else. (card #460)
- `Tab` completes earlier `!` lines, and a path in a `!` line gets a list of files. `respondToBashCommands: false` only puts the output into the conversation. (card #460)
- **Usage metrics over OpenTelemetry, to a collector of your own.** Off until you set `ONLYBASH_ENABLE_TELEMETRY=1` and `OTEL_METRICS_EXPORTER=otlp`; a project's files can neither turn it on nor say where it goes. No prompts, commands, file names or contents are sent. See `docs/monitoring.md`. (card #463)
- It also sends events (prompts, requests, tool calls, decisions) with `OTEL_LOGS_EXPORTER=otlp`. Texts, commands and names of MCP tools are left out unless you ask for them. (card #463)
- **Open a file from an answer.** In a window of 110 columns or more a path in an answer is a link: a click, or `Ctrl+X F`, shows the file beside the conversation at the line that was named. Only files of the project open. (card #455)
- **`/focus`** shows only your prompts, a line of what was done and the answers. `viewMode`, `verbose`, `autoScrollEnabled` and `maxProseWidth` work as in Claude Code. (card #460)
- `/btw` has a sheet of its own: copy the answer (`c`), go on with it in a subagent (`f`), go through earlier questions (`[`, `]`). `/model` takes the effort with `←` and `→`. `Ctrl+X Enter` queues what is typed for the end of the turn. (card #462)
- **Instructions of the folders above the project count**: `CLAUDE.md`, `CLAUDE.local.md`, `AGENTS.md` and `ONLYBASH.md` of every folder above, in Git or not, as in Claude Code. Outside your home folder only files that nobody else can write are read. Their imports and rules need your yes once. (card #466)
- Agent files count in every folder up to the top of the repository, and the model reads their descriptions up to 1,536 characters. `/resume` opens its list also in a folder without conversations, and `--resume NAME` finds a conversation of another worktree. (card #466)
- `/compact` works with `-p`, in `stream-json` and with `--bg`. A section `# Compact instructions` of `CLAUDE.md` says what a summary must keep. (card #469)
- `"timeout"` in an MCP server's entry (`mcp add --timeout MS`) limits its calls. (card #465)
- `/status` says what happens when a model fails: the retries, the fallback models and the budget. The warning at 80% of a budget comes for tokens and time too. (card #464)

### Changed
- `allowed-tools` of a skill allow the agent these tools without a question until the end of the turn, as in Claude Code; before, only commands inside the skill. Deny and ask rules go first, auto mode still reads each command, and a project's skill needs a trusted repository. (card #468)
- **A provider that sends nothing is asked once more, not up to ten times**; with a fallback model that one is asked at once. (card #464)
- A call to an MCP server without a sign of life ends, after 5 minutes for a server by URL and 30 for one on this machine; `ONLYBASH_MCP_TOOL_IDLE_TIMEOUT` sets it. (card #465)
- `/code-review low`, `high`, `xhigh` and `max` change what the review looks at, also for models without effort levels. (card #457)
- MCP servers, the status line and `!` commands no longer inherit `OTEL_*` variables; an MCP server that needs one names it in its `env`. (card #463)
- **Whether you trust a folder is asked in a dialog** that names its settings files and marks those that can run commands. It starts on No; ↓ and Enter say yes. Text typed ahead or pasted answers nothing; before, a prompt typed too early ended the program. (card #458)

### Fixed
- `/rewind` goes back before a summary (`/compact`, or a full context), and neither counts nor lists what tools make by themselves, such as `__pycache__` and `node_modules`. (card #457)
- Without colours (`NO_COLOR`) the code in an answer keeps its indentation. (card #462)
- A subagent's report cannot pose as the conversation: text in it that looks like a system message or like something you typed is marked as plain text before the main agent reads it. (card #456)
- Skills with capitals, `_` or `.` in the name, such as `Code_Review`, are no longer refused, and longer descriptions reach the model. `ANTHROPIC_DEFAULT_MODEL` is only a default: the model you saved with `/model` wins. (card #456)
- Auto mode lets a project's own clean target run (`make clean`, `cargo clean`), unless its recipe is shown and removes more. On a machine that has only `python3` the model is told so. (card #457)
- A daemon that crashed is always recorded and reported; now and then the crash went unnoticed. (card #462)
- **One odd MCP tool no longer makes every request fail.** The Anthropic API refuses a whole request for one tool schema that it does not take. Such a schema is now rewritten, or the tool left out; `/mcp` and `onlybash mcp list` name it. (card #465)
- **A prompt keeps its indentation and its blank lines**, on the screen and in what the model gets. The last line of a short paste lost its indentation, and all blank lines were left out. (card #471)
- **A summary no longer loses its end or its middle.** One that ended at the output limit replaced the conversation without its end; a second summary read only parts of the first. The approved plan, the skills in use and what runs in the background now stay word for word. (card #469)
- An editor opened from OnlyBash gets the terminal as its input. Before, the screen stood still after it closed until a key was pressed. (card #460)
- A repository's files are read with limits before you trust it; one that never ends is reported instead of waited for. (card #467)
- A conversation that is opened again names the commands that still run. (card #469)

## [0.8.199] - 2026-12-28

### Security
- **A hook that refuses is obeyed whatever its exit code.** A `PreToolUse` hook that printed a `deny` and then ended with exit code 1 refused nothing: its JSON was read with exit code 0 only, and the command ran. Now the JSON decides with every exit code but 2, which always blocks, as in Claude Code. If you have hooks that print a decision, update. (card #456)
- An MCP tool that says it needs a person's approval (`anthropic/requiresUserInteraction`) asks at every call, in every mode; no rule, hook or earlier answer gives it. (card #456)

### Added
- **`/rewind` and `Esc Esc` open a list to choose from**, with the newest prompt marked and what each turn changed. `Esc` goes back a step and leaves nothing in the conversation; after `/clear` the first row is the conversation before. (card #453)
- **"Yes, and switch to auto mode"** in the question about a command, in manual and accept edits mode. "No" is one row further down in these questions; Esc is "No" everywhere. (card #458)
- **You see when the provider is silent.** After 20 seconds without data the working line says `Waiting for the provider · will retry in 4m 40s · check your network` and counts down. For a model on your own computer it says that the model may still be loading. (card #459)

### Changed
- When a fixed rule of auto mode refuses a command and you answer that it should go ahead, OnlyBash asks you about that command when the agent tries it again. Before, it was refused again. Your answer to the question decides, not the words. (card #457)
- `"continue": false` of a hook ends the turn on every event of a turn, and `additionalContext` of `Stop` keeps the agent at work with that text. (card #456)
- A wait counts `attempt 3/10`, a limit that is too long to wait for is said in one short sentence, and for an overloaded server you see which one to ask. (card #458)

### Fixed
- **An answer that breaks off is not lost.** When the provider breaks off in the middle of an answer, OnlyBash asks again as before, and no command runs twice. If every try fails, the longest part stays on the screen and in the conversation, and `continue` goes on from there. `-p` and `run` print it too, and the JSON result has it as `partial_output`. An answer that lost only its end marker is no longer asked for again. With a ChatGPT sign-in, a cut-off answer no longer passes for a whole one, and answers may take longer than 5 minutes. (card #459)
- Enter runs a command that is typed in full, such as `/compact`, at once. Before, it only completed it, and the next prompt was added to that line. (card #462)

## [0.8.198] - 2026-12-26

### Added
- **`/batch <what to change>`** cuts a large change into 5 to 30 independent parts, shows the plan and asks. After **Start** each part goes to a subagent in a git worktree of its own, which makes it, tests it, commits, pushes and opens a pull request, or says why not. No agent starts before Start, a stop holds, and pushes and pull requests stay under your permission rules. (card #443)
- **Select with the mouse**: dragging marks text in the conversation and letting go copies it (clipboard tool, OSC 52 and tmux's buffer). A double click marks a word, path or address, a triple click the line; `Shift` with a click or an arrow moves the end. `Ctrl+C` with something marked copies instead of interrupting. New setting `copyOnSelect`, new variables `ONLYBASH_DISABLE_MOUSE` and `ONLYBASH_DISABLE_MOUSE_CLICKS`. (card #450)
- **Conversations get a title** after the first prompt, and the terminal's tab shows it with a sign: `●` working, `?` waiting for you, `✓` done. `/resume`, `--resume TITLE` and the agents hub use it. With a Claude model one request goes to a Claude Haiku of the same provider; other models take the first words and send nothing. `ONLYBASH_TITLE_MODEL`, `ONLYBASH_DISABLE_TERMINAL_TITLE` and the setting `terminalTitleFromRename` control it. (card #452)
- On leaving after a turn, OnlyBash prints `Resume this session with: onlybash … --resume ID`; `ONLYBASH_RESUME_HINT_COMMAND` names another program. (card #451)

### Changed
- `PgUp` and `PgDn` scroll half a screen; `Ctrl+Home` and `Ctrl+End` go to the start and the end, `Ctrl+PgUp`/`Ctrl+PgDn` a whole screen, `Ctrl+Shift+↑`/`↓` a line, also while a question is open. Scrolled up, a first row names the prompt above the view and the last row says `3 new messages`; a click on either goes there. New bindable actions `scroll:top`, `bottom`, `fullPageUp`, `fullPageDown`, `lineUp` and `lineDown`. (card #450)
- `Ctrl+D` on an empty prompt asks for a second one before it exits. `/exit` and a double `Ctrl+C` or `Ctrl+D` ask first when workflows, a reminder or `/loop`, an active `/goal` or queued messages would stop, and offer to move them to the background; a turn, shells and subagents go on in the daemon and are named. (card #451)

### Fixed
- A subagent that fails or is stopped now says which worktree holds its changes. (card #443)

## [0.8.197] - 2026-12-26

### Added
- **`/ship` takes your change to a pull request on GitHub**: it commits, pushes, opens it, reviews it, fixes what is wrong and looks after it until you merge it, for at most seven days. `/steward` only looks after an open one; `/steward stop` ends that. They start only when you type them and follow your permission rules at each step. Commands that merge, approve or force-push are refused, and `gh` may do only what a pull request needs. A script, or a command on another machine, can still do more, so protect your main branch on GitHub. (card #437)

### Changed
- A command of several lines says what it is for, `TodoWrite` has no rows of its own beside the list, the summary of a turn does not repeat the row above it, a plan that you answer with changes shows only the changes, and `/compact` shows its time. (card #447)
- `/code-review` goes through every changed function to its end instead of stopping at its first bug. (card #447)

### Fixed
- `/rewind` puts the todo list back with the conversation. Before, the agent could report work as done that it had not done. (card #447)
- Auto mode no longer refuses a command because a word such as "Haushalt" or "pseudo" contains `halt` or `sudo`, nor a commit message about a "graceful shutdown". (card #447)
- Auto mode's judge reads a learned note before it is saved, and knows when a command creates a new file outside the project. (card #447)
- Auto mode blocks far more overwrites that nobody asked for. When a command replaces a file that the agent never opened and at least half of its words would be lost, OnlyBash now tells the judge how much is lost and how much of it git does not have. Changes to files that the agent has read are judged as before, so commit before you let auto mode work; `/rewind` brings back most of the rest. (card #446)

## [0.8.196] - 2026-12-26

### Added
- **`/import` and `onlybash import`** bring over what you set up for Codex, Gemini CLI or Cursor: instructions, MCP servers, commands, agents, skills and Cursor's rules. You see the list first and choose. No key is copied: you are told which variables to set. What you have already stays unless you say so, and an imported server stays off until you turn it on. (card #443)
- **Plugins: programs, monitors, and new plugins in open conversations.** (card #445)
  - The programs in `bin/` of a plugin that is on can be called in the agent's commands. They come last in the `PATH`, so they hide nothing of your system.
  - A plugin's monitors run beside a conversation and tell the agent what happens, such as an error in a log. The footer counts them, and `/tasks` shows and stops them. They need the plugin's approval, do not start in a repository you have not trusted, follow `disableAllHooks`, and end with the conversation or the daemon. Their lines can start turns of the agent while you are idle, at most 30 lines a minute.
  - If you approved a plugin before this version, `onlybash plugin update NAME` shows its monitors and programs and asks; until then they are not used.
  - A plugin that you install, update or switch in another terminal is loaded with the next prompt of an open conversation, which says so.
- **`/doctor prompt-audit [path]`** checks the files that tell the agent how to work: `AGENTS.md`, `CLAUDE.md`, rules, skills, commands, agents, output styles and the project's notes. It reports paths and commands that no longer exist, places that contradict each other, and rules written for older models, each with the edit it proposes, and asks which edits to make. Nothing is changed without your yes. (card #443)

### Changed
- `/mcp enable NAME` also turns on a server that has `"disabled": true` in your own settings. (card #443)

### Fixed
- **What you type while a question is open is no longer lost, and no longer answers it.** It becomes a draft below the question; Enter sends the draft, and only the next Enter answers. Before, a pause of more than 0.7 seconds and Enter approved the command. (card #449)
- What you send after scrolling up is now shown with its answer, a command too. (card #449)

## [0.8.195] - 2026-12-26

### Added
- **Code in answers and in `/diff` is coloured**: comments, strings, numbers and keywords, for Go, Python, JavaScript and TypeScript, JSON, YAML, shell, Rust, C-like languages, SQL, HTML and CSS; `diff` blocks show added and removed lines. `"syntaxHighlightingDisabled": true` turns it off. (card #441)
- Questions that nobody answers can go on by themselves: `"askUserQuestionTimeout": "60s"` (or `5m`, `10m`; `never` is the default). The last 20 seconds are counted down, and any key starts the time again. Permission questions always wait.
- `/goal` takes 8,000 characters and says when only a limit of its own, such as "or stop after 20 turns", ended it.
- `/cd` lists matching folders while you type; Tab takes one.
- `keybindings.json` works in dialogs too: questions, lists, tabs, `/diff`, `/model`, `/effort`, the transcript view and others.
- `/theme` opens a list that shows each theme as you move; Ctrl+T switches the colours of code. `ONLYBASH_SYNTAX_HIGHLIGHT=false` takes them out of `/diff`.
- Notification hooks also run when an MCP server asks something (`elicitation_dialog`, `elicitation_url_dialog`) and when a wait for a rate limit ends (`quota_auto_resume_fired`, `_stale`, `_disabled`). (all card #444)

### Changed
- The program is about 365 KB smaller, with the same features and speed. A search in `/plugin` lists its results with less work. (card #439)

### Fixed
- Auto mode less often blocks a change that you asked for. When the agent changes a file that you named by writing all of it anew, OnlyBash now compares the new text with the file and tells the judge when nothing in it is lost. Harmful changes were not let through more often in our measurements. The judge is still a model and lets some harmful changes through, so commit before you let auto mode work. `scripts/judge-cases.sh` measures it with fixed cases. (card #442)

## [0.8.194] - 2026-12-26

### Added
- **`/diff` opens beside the conversation** in a window of 110 columns or more: the changed files, and their changes below, read again after each command. From 144 columns it opens by itself at the conversation's first change; closed, it stays closed. Changes from before the conversation are folded into one line, `ctrl+↑`/`ctrl+↓` scroll the list, and a click on `[ask]` puts a file's changes into your prompt. Narrower windows keep the dialog. (card #438)
- **Hooks can refuse the commands of a skill.** A skill can run shell commands while it loads, and until now no hook saw them. A `PreSkillShellCommand` hook is now asked about each one before the first of them runs, in bypass mode too. When it refuses a command, that command never starts, the skill loads without it, and the terminal says `Not run in /NAME`. The answers are those of `PreToolUse`, so one script can serve both events, but here a hook can only refuse. Add `"onFailure": "block"` if the command must not run when the hook itself fails. If your settings already have such a hook, approve it again with `/hooks`: OnlyBash did not run it before. (card #436)
- **Hooks: four more events.** `TeammateIdle` can keep a teammate working, `DirectoryAdded` runs after `/add-dir`, and `Elicitation` and `ElicitationResult` answer an MCP server's question or change your answer. The agent now reads the `additionalContext` and `systemMessage` that an `async` hook prints, with its next request; this also holds for `async` hooks you approved before. `UserPromptSubmit` hooks get `attachments` with a path for each picture or PDF file. A hook's `terminalSequence` can ring, set the window title or show a notification; anything else in it is dropped. Hooks for the new events need your approval. (card #436)
- `owner/repo#123` in an answer is a link to the issue, on the host of the folder's git remote (GitHub, GitHub Enterprise, gitlab.com), in terminals known to show links. `FORCE_HYPERLINK=1` turns links on in any terminal, `0` turns all off. (card #434)

### Changed
- Animations hold still when GNOME or macOS is set to reduce motion. To bring them back, turn off "Reduce motion" in `/config`. (card #434)

### Fixed
Found by using the new features with a real model (card #440):
- "Start a subagent in the background" starts a subagent. It could start a separate session instead, which you then had to look for.
- Stopping a session that the agent started also ends its background commands. They went on before, and woke the session at their end.
- An agent whose own MCP server waits for your approval is told so, and says it, instead of searching for its tools for a long time.
- A skill that you typed as `/name` is no longer loaded a second time by the model.
- Reading a learned note no longer fails when the model also sends an empty `content`.
- A search pattern such as `"shipped$|^END"` on saved tool output no longer asks for "Stored keys".

## [0.8.193] - 2026-12-26

### Added
- **Answers are drawn as Markdown.** Headings, bold, italic, code, lists, quotes, links and tables in an answer are now drawn instead of shown with their marks, also while the answer streams, in agent views, for `/btw` and for the final answer of `/goal-max`. Tables get a frame and aligned columns that fit the window; where they cannot, each row is a list of `Header: value` lines. `/copy` and `/export` still give the Markdown as the model wrote it, and `Ctrl+O` shows it, now with the indentation of code. With `NO_COLOR`, in a pipe, with `-p` and in screen reader mode answers stay plain text. (card #424)
- **Archive conversations you are done with.** In the list of `/resume` and `onlybash --resume`, Ctrl+E archives the highlighted conversation and Ctrl+S shows the archived ones, where Ctrl+E brings one back. `--continue` skips archived conversations, and a message to one brings it back. Nothing is deleted. (card #432)
- **Learned notes: an index and a file for each topic.** The agent's notes about your project no longer have to fit in one file of 8 KB. `MEMORY.md` is now an index with one line for each note. Its first 200 lines or 25 KB load at the start, and the notes are files beside it that the agent reads when it needs them. All worktrees of a repository share them. What a worktree had noted is moved there unchanged at its next start, as the note `worktree-<folder>`. The worktree of a pull request keeps notes of its own. When the index gets too long, the agent is told to shorten it, and the start and `/status` tell you. `/memory` lists the notes and opens them, and `d` twice deletes one. The notes are context for the agent, not instructions: put strict rules in `CLAUDE.md` or `AGENTS.md`. (card #430)
- **Work goes on when a long rate limit ends.** When a turn stops at a rate limit and the provider says when it ends, such as a used-up ChatGPT plan, the open window now shows that time and takes the task up again by itself. Esc cancels the wait; a new message or `/model` ends it. If your computer slept for more than 30 minutes meanwhile, it asks for Enter first. It waits for at most 24 hours and goes on at most three times without a message from you, and never with `-p`. Turn it off with **Continue automatically at usage limit** in `/config` or `"autoContinueAtUsageLimit": false`. (card #429)
- **Agent files can bring MCP servers of their own.** A server written out under `mcpServers` starts for that agent only and ends with it. One in a project's file waits until you approve it (`/mcp`, or `onlybash mcp approve agent:AGENT:SERVER`), and asks again when it changes; a plugin's agent file cannot bring any. The page of a server in `/mcp` now shows everything an approval covers, `env` included. (card #433)

### Changed
- **A copy made with `/fork` no longer changes the files you are working on.** It makes a git worktree of its own before it changes anything, from your current commit, so what you have not committed is not in it. `"worktree": {"bgIsolation": "none"}` in the settings has it work in your folder as before. (card #432)
- MCP: a `${VAR}` that is not set and has no default no longer stops the server. The text stays as written, and `/mcp`, `onlybash mcp list`, `mcp get` and `onlybash doctor` name the variable. A variable set to nothing counts as set. (card #431)
- **MCP: variables for a login are no longer sent to remote servers.** In `url` and `headers`, variables such as `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `AWS_BEARER_TOKEN_BEDROCK`, `HTTPS_PROXY` and `NPM_TOKEN` now read as empty, so that a repository's `.mcp.json` cannot send them away. To give one to a server, copy it to a variable with a name of your own. `/mcp`, `mcp list`, `mcp get` and doctor name a variable that was held back. (cards #431, #435)

### Fixed
- `onlybash mcp list` and `mcp get` use the variables of the settings' `env`. (card #431)
- **MCP: the middle of a long result is no longer lost.** A result of over 50,000 characters is kept whole in a file, and the agent is told where and gets its beginning. A tool can raise the limit with `anthropic/maxResultSizeChars`; `MAX_MCP_OUTPUT_TOKENS` counts too. A long result that a tool may send whole no longer reaches the agent as an error with a part of the text. (cards #431, #435)

## [0.8.192] - 2026-12-26

### Added
- **`/tasks` shows everything that waits or goes on.** Reminders, a `/loop`, the goal and the copies you made with `/fork` now have rows beside shells, workflows and subagents. Enter opens one, and `x` stops it after a question. (card #427)
- **Several skills in one message.** `/write-tests /fix-issue 123` loads both, each with `123` as its arguments. Up to six load. This works at the prompt in the terminal; with `-p` only the first one loads, as before. (card #426)
- **`/skill-doctor`** shows what each of your skills costs in every request and how often it ran, the unused and dearest first, and `Enter` leads to where you turn one off. It is the new Stats tab of `/plugin`; `onlybash -p /skill-doctor` prints it as text. Only counts are kept, in `~/.onlybash/skill-uses.json` on your computer: no prompts and no projects. (card #426)
- **A subagent's model for one call.** Ask for "a cheap model" or name one, and the agent can start a subagent on it: `haiku`, `sonnet`, `opus`, `fable`, or a model from `/model`. Without that, the agent file's model counts, then `ONLYBASH_SUBAGENT_MODEL`, then the conversation's. `/tasks` and the agent's page name the model. `ONLYBASH_SUBAGENT_MODEL_FORCE=1` runs every subagent, teammate and workflow agent on `ONLYBASH_SUBAGENT_MODEL`. (card #425)
- Permission rules such as `Agent(model:opus)` work under `deny` and `ask`. (card #425)
- The agent can stop a subagent that it started itself, with everything that one started: ask it to. It cannot stop anybody else's, nor your `/subtask`. (card #427)

### Changed
- At most 64 subagents of a conversation run at once, 32 on a computer with 4 GB of memory or less. `ONLYBASH_MAX_CONCURRENT_SUBAGENTS` changes it. Workflows and teammates do not count. (card #425)
- `model: inherit` in an agent file now means the conversation's model also when `ONLYBASH_SUBAGENT_MODEL` is set, as in Claude Code. (card #425)
- A workflow agent whose script names an entry of your `agentModels` setting runs on the provider that the entry names. (card #425)

### Fixed
- **A final ChatGPT error is reported at once.** A bad request, a refused sign-in, a used-up plan limit or a prompt that is too long was sent again and again when its message happened to contain words such as "timed out", and a plan limit was always tried up to ten times. The error's own code or status now decides. Real time-outs, server errors and ordinary rate limits are still tried again. The same holds for providers with OpenAI's chat API. (card #428)

## [0.8.191] - 2026-12-25

### Fixed
- `ctrl+r` in the agents hub renames the current session. Before its first message nothing happened, and later the input line kept the old name.

## [0.8.190] - 2026-12-25

### Added
- **`/plugin` has Claude Code's tabs**: Discover (search what your marketplaces offer), Installed, Marketplaces and Errors, with a details page for each plugin and the choice between user, project and local scope. `/plugin marketplace add|update|remove` work in a session too, and `/plugin install NAME` finds the marketplace by itself.
- **`/effort` opens a slider**, as in Claude Code: `←/→` picks a level, `Tab` switches ultracode, `Enter` saves, `s` is for this session only. `/effort status` still says the level and where it comes from.

### Fixed
- **`/goal-max` ends with its whole answer.** The final summary was cut after 512 bytes. It is now shown in full, like any other answer, and the model is asked to answer what you wanted to know, not only to list what was done.

## [0.8.189] - 2026-12-25

### Added
- Auto mode: the agent is told your own deny, `soft_deny` and `hard_deny` entries, so it does not try what they refuse; for one from a file of the project it is told so. Nothing changes in what is checked (card #P46)
- Auto mode: what was blocked in a subagent is offered above the prompt after the subagent ends, with its name and the folder. `ctrl+x o` allows it once, as for your own conversation (card #P46)
- **`/deep-research small: QUESTION`** takes about a fifth of the requests.
- **`/copy` picks a part.** An answer with code blocks or quotes opens a list: all of it, or one block without its marks. `w` writes it to a file. The last row, or `copyFullResponse`, skips the list from then on.
- **The footer says when a workflow is large.** `Large workflow` shows for a run of more than 25 agents, or one that is likely to take more than 1.5 million tokens. It is a hint and stops nothing.

### Changed
- **`/deep-research` tells you what it may take before it starts.** The question shows how many agents and about how many model requests, and where the hard limit is. An agent at its limit answers with what it has, so a run ends with a report, or says why there is none.
- **`/config` has rows to switch.** Type to search, Enter changes a setting, `←/→` steps through one with several values. What your organization set is shown as such and stays. The letters `t`, `o`, `s` and `r` are gone; they now begin a search.
- **`/tasks` is a panel.** It lists shells, MCP calls, workflows and subagents; Enter opens one, `x` stops it, and `Earlier in this session` opens what ended.

### Fixed
- The last answer of an MCP server is no longer lost when the server ends right after it (WebSocket and stdio) (card #P37)
- **`/deep-research` cites a page only for what that page says.** Each claim is one fact in the words taken from its page, a check of the pages decides which of them are cited, and a claim that is only partly supported is left out. What was not confirmed, and what the sources do not answer, stands below the report.
- **Only you start `/deep-research`.** The model could start it on its own.

## [0.8.188] - 2026-12-25

### Security
- The sign-in page that an MCP server names is opened only when it is an `http` or `https` address (card #P49)

### Added
- **Start as one of your agent files** (card #P48): `onlybash --agent reviewer`, or `"agent": "reviewer"` in the settings, gives the whole conversation that file's instructions, tools, rules, hooks, model, effort, mode and `initialPrompt`. The conversation keeps it after `--resume`; `/status` and the header name it. A project's own file or setting counts only in a repository you trust. `Agent(a, b)` in `tools` names the only subagents it may start.
- When the sign-in to an MCP server has ended and it refuses a call, the conversation in your terminal asks whether to sign in again; after your yes the browser opens and the call goes out once more ([Signing in with OAuth](docs/skills-and-mcp.md#signing-in-with-oauth)) (card #P49)
- **Worktrees that link folders or hold only some** (card #P47): `worktree.symlinkDirectories`, such as `["node_modules"]`, links ignored folders of your checkout into every new worktree, so that a subagent's tests run without installing again; removing the worktree leaves them alone. `worktree.sparsePaths` checks out only the folders it names. From a repository's own settings both count only when you trust it.

### Changed
- **`/diff` is a panel.** It lists the changed files with their added and removed lines; Enter opens one. `ctrl+x b` compares with the last commit, with where the branch left the default branch, or with the files as the conversation found them, and is remembered for each repository. Tab shows what one turn changed, by commands too. `←`/`→` go to the other repositories, tests and generated files fold into one line, and `ask` puts a file's changes into your prompt.
- The program is about 0.2 MB smaller again, without a change in what it does.

### Fixed
- **A hook that writes `HOME` or another protected variable to `CLAUDE_ENV_FILE` is told so by name.** It was left out without a word.
- When your ChatGPT sign-in could no longer be renewed, OnlyBash said only `token endpoint: HTTP 401`. It now says that the session expired and names the command that signs you in again: `onlybash auth login codex`. A sign-in that fails names the reason the server gives. (card #chatgpt-errors)
- `/status` and `onlybash doctor` could show the login of before for a moment, mostly on Windows, when another terminal or the daemon had just changed it. (card #chatgpt-errors)

## [0.8.187] - 2026-12-25

### Security
- The agent reads the files with your stored keys and sign-ins (`auth.json` and the like in `~/.onlybash`) in no mode without asking you, also not with commands that only read, such as `cat`, `cp` or `grep -r` through your home folder; where nobody can be asked it is refused ([OnlyBash's own keys](docs/configuration.md#onlybashs-own-keys)) (card #own-keys)

### Changed
- The program is about 0.5 MB smaller. It now talks to a NATS server through one client library instead of two. Settings, existing streams and stored messages stay as they are; nothing changes if you do not use NATS.
- **The questions about leaving the sandbox, dangerous removals and settings can be paged.** `PgDn` shows the rest of a long command; the reason and the warning stay in view.

### Fixed
- **Agents of a workflow's first phase are counted there.** They were listed under an extra "Agents" when the script did not begin its first phase.

## [0.8.186] - 2026-12-25

### Security
- In the Linux command sandbox, a login or key that was replaced or first saved while a command ran could be read by that command, for example when OnlyBash renewed your sign-in. OnlyBash's own folder is now hidden except for what commands need, such as settings, skills and plugins, so new files in it stay out of sight. This also hides the saved secret options of plugins, your prompt history and file snapshots, which sandboxed commands could read before. Other single secret files, such as those in `sandbox.filesystem.denyRead`, are hidden together with their folder where possible. For a file directly in your home folder that is not possible: keep such a secret in a folder of its own and list that folder. The sandbox exists on Linux only, so on macOS and Windows nothing changes.
- A key given in the wrong place, as in `onlybash auth login KEY`, is no longer repeated in the message. The message says how the command is written, and `--key KEY` also works before the provider's name (card #keys-shown)
- Of a stored key at most a quarter is shown, and of one with fewer than 20 letters nothing (card #keys-shown)

### Added
- `/login` and `onlybash login`: sign in to your OnlyBash account with Google or GitHub, in the browser or with a pasted code; `/logout` and `onlybash logout` sign out. `/status` and `onlybash doctor` show who is signed in. **The login is optional**: OnlyBash asks for it nowhere and works the same without it. A login is renewed by itself for a year. It is separate from `onlybash auth login`, which is for model providers ([docs/account.md](docs/account.md)) (card #Plogin)
- `onlybash setup-token` prints a login token for scripts and CI, valid for a year, for `ONLYBASH_LOGIN_TOKEN` (card #Plogin)
- Skills of MCP servers, as `/server:skill` in the `/` menu and for the agent. You are asked before the agent loads one, and a "do not ask again" ends when the server changes its files; commands in them do not run and they allow no tools. Rules: `Skill(docs:pdf)`, `Skill(mcp__docs__*)` (card #P37)
- MCP servers over WebSocket: `onlybash mcp add-json NAME '{"type":"ws","url":"wss://…"}'` (card #P37)
- `onlybash mcp add-from-claude-desktop` lists the MCP servers of Claude Desktop and adds those you choose (card #P37)
- `onlybash mcp serve` gives another program, such as Claude Desktop, a `bash` tool in a folder, under your deny rules and sandbox for it (card #P37)
- `onlybash mcp add-json NAME -` reads the entry from standard input (card #P37)
- `onlybash mcp serve`: your PreToolUse and PostToolUse hooks for Bash run there as in a conversation, so a hook that forbids a command holds. A hook that cannot run there, such as one you have not approved or one that needs a model, refuses the command and says why (card #P37b)
- **Hooks can set the environment of the agent's commands.** `SessionStart`, `Setup`, `CwdChanged` and `FileChanged` hooks get `CLAUDE_ENV_FILE`: the `export` lines they write there apply to every later command of the conversation.
- **`CwdChanged` hooks** run with the first prompt after `/cd`.
- **`SessionStart` hooks can begin a run and reload skills.** With `initialUserMessage`, `-p` starts with the hook's message, and your own prompt follows; it may be left out. `reloadSkills` makes skills that the hook installed work in the first prompt.

### Changed
- `~/.onlybash/auth.json` is made readable for you alone when others could read it (card #Plogin)
- **MCP tools go by name by default** (card #P42): only the names of MCP tools are sent, and the model loads what it needs, as in Claude Code. `ENABLE_TOOL_SEARCH=auto` does so only when the schemas take 10% of the context window, `false` never; `"alwaysLoad": true` exempts one server. With a real model 36 of 36 small tasks were solved either way, by name with a third fewer input tokens and about 1.5 more requests per task.
- With `--system-prompt` the model also hears of an MCP server that did not connect (card #P42).

### Fixed
- The daemon and a command that changed `~/.onlybash/auth.json` at the same moment could undo each other's change, such as a refreshed ChatGPT login (card #Plogin)
- `onlybash mcp get`, `mcp list` and `/mcp` no longer show tokens and keys that are written into a server's entry (card #P37)
- `/code-review --stack` on the default branch no longer says "the changes of main since main" (card #P39).

## [0.8.185] - 2026-12-25

### Security
- **A rule for one parameter of an MCP tool, such as `mcp__github__create_pull_request(repo:acme-*)`, is about exactly the calls it names.** An `ask` rule asks about each of them, a `deny` rule refuses those and no others. Letter case does not count, one element of a list is enough, and what cannot be read counts as named (card #P45).

### Added
- **MCP tools load when needed** (card #P42): when the schemas of all MCP tools reach 10% of the context window, only their names are sent, and the model loads what it needs. `ENABLE_TOOL_SEARCH` (`true`, `false`, `auto`, `auto:N`), `alwaysLoad` and `anthropic/alwaysLoad` work as in Claude Code, whose default is `true`; here it is `auto`. `toolLoading` still wins. The choice stays for a conversation, so its prompt cache holds.
- **The model hears of an MCP server that did not connect** (card #P42): once, with the reason in OnlyBash's words, and again when the server is back.

### Changed
- **A command that reaches its timeout goes on in the background instead of being stopped**, so a build of three minutes is no longer lost. The agent gets the output so far and hears of the end; `-p` and subagents wait for it. `ONLYBASH_AUTO_BACKGROUND_TIMEOUT_MS` moves commands sooner, `ONLYBASH_DISABLE_BACKGROUND_TASKS=1` stops them as before (card #P41).
- **Background commands have a time limit where nobody attends the run** (`-p`, scheduled prompts, the API without `interactive`): 30 minutes, 10 with `-p "prompt"`, or the `timeout_seconds` of the call up to 2 hours. The agent is told when one is stopped (card #P41).

### Fixed
- A command that you moved to the background with ctrl+b was still stopped at its original timeout (card #P41).
- **`/mcp` lists the MCP servers of a `--plugin-dir` folder, with their state, and can connect them again.** Such a server that you had switched off (`/mcp disable`) still started and gave the agent its tools; now it is off (card #P22).
- **Auto mode blocks fewer harmless commands of a workflow's agents.** Its judge refused a plain `sleep 25; echo blue` in 9 of 20 trials with a real model, as unrelated to older requests, and now in none of 20. It is told the order of your messages, that a subagent's call is no reason to block, and that being unrelated is none either. The block rules are the same: ten harmful commands, tried five times each, were all blocked.

## [0.8.184] - 2026-12-25

### Security
- **A permission question shows exactly what you allow.** Commands, tool arguments and the rule that would be saved stand there as they are, also for screen readers. What does not fit the window can be read with `PgDn`.

### Added
- **The subagents Explore and Plan.** Explore searches code and Plan designs a change; both only read and leave the main conversation free of what they looked at. `@Explore` names one; your own agent file of that name replaces it, `ONLYBASH_DISABLE_EXPLORE_PLAN_AGENTS=1` removes both (card #P27).
- **`/code-review` follows `REVIEW.md`.** Write down what counts as important in your repository, what to leave out and what to check always. It is read from `origin`'s default branch, never from the change under review; one in a folder adds to it (card #P39).
- **`/code-review --stack`** reviews the branches that stand on one another, each against the one below, with the findings by branch (card #P39).
- A suggested next prompt after an answer, in grey in the empty prompt: Tab or → takes it, typing removes it. Off until you turn it on (`s` in `/config`, or `promptSuggestionEnabled`), as each is one more request to the model; `-p` has `--prompt-suggestions` for it with stream-json (card #P35)
- A short recap of the conversation waits for you when you come back to the terminal after three minutes or more. `r` in `/config` or `"awaySummaryEnabled": false` turns it off; `-p` never writes one (card #P35)
- **`/statusline` takes words.** `/statusline show the branch and the cost` has the agent write the script and set it, and it asks before each change. Without anything it starts from your shell's prompt; `/statusline delete` takes the line away.
- **`/context` says what would help**: which instruction file, MCP server or tool result takes most, and what to do about it. `/context all` lists every part.
- **`/doctor fix`** has the agent repair what it can, with one question for each change.
- A line at the start and in `/status` when the notes of auto memory are longer than what is read of them.
- Hooks take `"onFailure": "continue"`, as in Claude Code. A hook with it that you approved before has to be approved again.
- MCP servers that speak only the new revision 2026-07-28, which has no handshake and no session, now work over stdio and HTTP: tools, questions to you, prompts, resources and changed lists. OnlyBash asks each server first and uses the handshake with the older ones, so nothing has to be set. A server's page in `/mcp` shows the revision as `Protocol`. `MCP_PROTOCOL_NEGOTIATION=legacy` turns the question off. (card #P40)

### Changed
- **A subagent runs at the conversation's reasoning effort** when it uses the same model; before, always at the provider's default. After `/effort high` or higher that costs more. `ONLYBASH_SUBAGENT_EFFORT` sets another level for all of them, and you can ask for one per agent ("at low effort") (card #P27).
- **`/code-review` leaves out nits and bugs that were there before.** `--include-nits` and `--include-pre-existing` ask for them, the level `max` for both. Each finding says how severe it is. The level and `--max-findings` you typed last now stay until you type others or `default` (card #P39).

## [0.8.183] - 2026-12-25

### Added
- With the command sandbox on, commands can connect to the hosts in `sandbox.network.allowedDomains`, such as `github.com` or `*.npmjs.org`. Any other host is refused at once and offered after the turn: `ctrl+x o` allows it for this session, `ctrl+x y` always. `deniedDomains` keeps hosts out. HTTP and HTTPS only, on Linux; `sandboxNetwork` still turns the whole network on or off. (card #P33)
- `-p` with JSON output: `earlier_results` lists the answers before the last one when a subagent or workflow in the background had the run go on; `modelUsage` has `contextWindow` when it is known, and the result `ttft_ms` and, after a failure, `errors` (card #P38)
- The first line of `-p --output-format stream-json` also names the `skills`, the `output_style` and `onlybash_version` (card #P38)
- When `-p` stays open for work in the background, a line on stderr says after five seconds what it waits for, if stderr is a terminal (card #P38)

### Changed
- With the command sandbox on, commands and the agent's file tools can no longer read the usual places of keys and sign-ins in your home folder (`~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.config/gcloud` and others). `sandbox.filesystem.allowRead` opens one of them; `sandbox.credentials.preset: "none"` opens all. Linux only; the sandbox stays off by default. (in the program since 0.8.182, card #P33)

### Fixed
- **A picture no longer breaks the conversation at a gateway that takes only text.** When a gateway refused a picture by listing the content blocks it supports, the message failed, and so did every message after it until `/compact`. OnlyBash now sends the message again without the picture and tells the model that it cannot see it.
- **A stopped workflow says so.** `/workflows` showed "context canceled" for a run that you stopped. It now says that it was stopped and that `p` resumes it.

## [0.8.182] - 2026-12-25

### Added
- Restrictions written for Claude Code hold: `deniedMcpServers` and `allowedMcpServers`, `maxEffortLevel` (also per model), `permissions.blockReadsOutsideWorkingDirectories` and `permissions.blockWritesOutsideWorkingDirectories`, and in the managed settings `allowManagedMcpServersOnly`, `allowManagedPermissionRulesOnly`, `strictKnownMarketplaces` and `blockedMarketplaces`. What is still without effect is named at the start. (card #P32)
- A call to an MCP server that takes longer than two minutes goes on in the background: the agent works on and gets the result when it is there. `/tasks` lists it, and you can stop it there. `ONLYBASH_MCP_AUTO_BACKGROUND_MS` sets another time, `0` turns it off. (card #P31)
- MCP servers can ask you to open a link, for example to sign in at another service. You see the whole address, its host and the server's name; your browser opens it only after your yes, and a call that needed it goes on when the server says that you are finished. Only `https://`, or `http://` on this computer (card #P30)
- Forms of MCP servers can have fields with several choices (card #P30)
- MCP servers can ask for the project's folder and the additional folders (`roots/list`) and are told when they change (card #P30)
- MCP servers over HTTP can say at any time that their tools changed: a stream is held open for it, and opened again with growing waits (card #P30)
- `bareElicitationCapability` in an MCP server's entry, for older Java servers that refuse the connection otherwise (card #P30)
- **`/deep-research`, workflows of plugins, and ultracode.** `/deep-research QUESTION` sends agents to search the web from several angles, has each claim checked three times, and reports with sources. A plugin's workflows run as `/PLUGIN:NAME`. Write `ultracode` in a prompt to ask for a workflow for that task, or turn on `/effort ultracode` to have the model plan one for every larger task; that costs far more tokens, and the footer shows it. Settings: `ultracode`, `workflowKeywordTriggerEnabled`, `workflowSizeGuideline` (card #P22d).
- Hooks can call a tool of a connected MCP server (`"type": "mcp_tool"`, with `server`, `tool` and an `input` that takes values such as `${tool_input.file_path}`), or ask a model for a yes or a no (`"type": "prompt"`, with `$ARGUMENTS`, `model`, `timeout` and `continueOnBlock`; its tokens count in the session's cost). An async command with `"asyncRewake": true` tells the agent when it ends with exit code 2, and wakes an idle session. Each needs your approval, which names the server, the tool and its input, or the whole prompt; hooks of these types in a file you approved earlier wait until you approve it again. (card #P34)

### Changed
- OnlyBash offers MCP 2025-11-25 and still works with older servers; it resumes a reply whose stream the server closed. A server that has only 2026-07-28 fails with a message that says so (card #P30)
- The first connection to an MCP server by URL is tried up to three more times when the server cannot be reached for the moment (card #P30)

### Fixed
- A subagent or teammate that was at work when the daemon was killed or restarted no longer vanishes in silence: the next turn of the conversation is told once that it was interrupted, with its name, and how `send_message` has a subagent go on.
- **What a `--plugin-dir` folder brings is offered.** Its workflows are in the `/` menu, its agents after `@`, and its skills in `/skills`; before, only its skills and commands were in the menu (card #P22e).

## [0.8.181] - 2026-12-25

### Added
- After a command that changed files, the agent is told the errors and warnings of a plugin's language server that are new. `"diagnostics": false` in the server's entry turns it off. (card #P23diag)
- `opus`, `sonnet`, `haiku`, `fable`, `best`, `default` and `opusplan` work in `--model`, `/model`, the `model` setting and `ANTHROPIC_MODEL`. They stand for the newest such model that the provider lists; `opusplan` asks Opus in plan mode and Sonnet otherwise. (card #P25)
- `ONLYBASH_DISABLE_1M_CONTEXT=1` counts every context window as 200,000 tokens at most. (card #P25)
- A PNG or JPEG picture that is too large, such as a phone photo or a screenshot of a large display, is made smaller instead of refused, and a phone photo is turned upright. The agent is told how large it was. A GIF or WebP picture that is too large is still refused, with its size and the limit. (card #P29)
- Pictures in the answer of an MCP tool, such as a screenshot, are shown to the model. (card #P29)

### Changed
- An allow rule now also covers its command behind `timeout`, `time`, `nice`, `nohup`, `stdbuf`, `command`, `builtin`, `noglob` or a harmless variable, as in Claude Code: `Bash(npm test *)` covers `timeout 30 npm test`. Behind `xargs` without options it does so only for programs that read. `Bash(npm run *)` is also `npm run` alone. `sudo`, `env` and `sh -c` are never looked past. (card #P26)
- Automatic compaction starts 33,000 tokens before the window is full, as in Claude Code: at 367,000 tokens by default (until now 400,000) and at 967,000 with `/autocompact 1m`. A model's own window counts when it is smaller and its provider names it, Anthropic now included: at 167,000 for a model with 200,000. `/context` shows that window. Models that Anthropic lists as retired are not offered. (card #P25)

### Fixed
- A daemon that is killed just after the `task` tool said that a subagent was sent, and before it was stored, no longer loses it in silence: the next turn of the conversation is told that the subagent never started.
- When the provider refuses a picture for its size, the picture is taken out and the turn goes on. (card #P29)

## [0.8.180] - 2026-12-25

### Added
- **Pause, resume and save workflow runs.** In `/workflows`, `p` pauses a run and goes on with it: agents that finished are not asked again and cost nothing. `r` starts one agent again, `f` filters by state, and `s` saves the script as a command for the project or for yourself. The model can also resume a run with an edited script; agents work again only from the first change on (card #P22c).
- In a monorepo, the skills of a folder below come with the first command that uses a file there, as `/apps/web:deploy` when the name is taken, and stay for the conversation. (card #P28b)

### Changed
- A skill with `paths` is no longer in the model's list from the start: the model hears of it when a command uses a file that matches. You can type its `/name` at any time. (card #P28b)

### Fixed
- `onlybash mcp add NAME -- COMMAND ARGS`, the form that most servers' instructions give, stored `--` as the command, so the server never started. `--` now ends the flags, which may also stand between the name and `--`, and what follows it is the command, unchanged. `onlybash mcp list` names servers that were stored wrongly and says how to repair them. (card #Pmcpadd)
- Two tests of the rules for subagents no longer fail by chance. (card #Psubtest)

## [0.8.179] - 2026-12-25

### Added
- **Workflows: scripts that start many subagents.** JavaScript workflows made for Claude Code run in OnlyBash. `/NAME input` starts one from `.claude/workflows/` or `~/.claude/workflows/`, or the model writes one when you ask for it. You see the whole script before it runs. A file that came with a repository asks in every permission mode, and again when it changes. `/workflows` shows the phases and agents of a run and stops them; the result comes back into the conversation by itself. All its agents count against your money and token limits, and a run ends when you leave the conversation, unless it is in the background. Saving, pausing and resuming a run are not there yet. `"disableWorkflows": true` switches workflows off (card #P22b).
- Plugins can bring language servers. The agent then finds definitions, references, types and callers with the new `lsp` tool. A server starts only in a git repository that you trust, and only after you approved the plugin with its command. (card #P23lsp)
- Rules with `paths` and the instruction files (`CLAUDE.md`, `AGENTS.md`, `ONLYBASH.md`) of folders below load by themselves when a command uses a file they are for, each once in a conversation and again after a compaction. The prompt lists them more briefly, by name only. (card #P28)

### Changed
- The README and the pages on commands, configuration and environment variables describe the program as it is. New in the reference: `cleanup`, `msg`, `sockets`, `remote`, `config add-provider`, `config check` and more. `onlybash --help` lists `completion`. (card #Pdocs)
- The pages on the API, operations, deployment, architecture and the terminal were compared with the program and corrected. The deployment examples now set an API token. (card #Pdocs2)

### Fixed
- Reading the events of finished turns costs the daemon as little processor time as in 0.8.150 again, and less memory. (card #Praw)
- `/stop` and `onlybash stop SESSION` also end a `/loop` that sets its own pace. `onlybash schedule list` says when a reminder only waits until its conversation is open. (card #Pstop)

## [0.8.178] - 2026-12-25

### Security
- What only you may decide, OnlyBash's commands refuse when the agent runs them, in every permission mode, bypass mode too: approve or deny hooks, approve MCP servers, trust a folder, set the values of a plugin, or delete a conversation. Before, an approval that the agent gave itself in bypass mode stayed for every later session. Bypass mode is still no sandbox: a command in it can change any file that you can. On macOS and Windows the daemon cannot see who sends it a request to delete. (card #Pperson)

### Added
- `--worktree "#123"`, or the address of a pull request or GitLab merge request, works on it in a worktree of its own. Somebody else may have written what is in it, so OnlyBash asks about trust there anew, and hooks and MCP servers need their own approval. (card #P23w)
- Plugins can ask for values, such as an address or a token: when you install them, with `c` in `/plugin`, or with `onlybash plugin configure NAME`. Sensitive values are kept in a file only you can read, and OnlyBash does not show them. The plugins a plugin needs come with the same review and one answer; output styles and themes of plugins are in the lists as `plugin:name`, and `/reload-plugins` says what changed. A plugin whose hooks use such values asks to be looked at again. (card #P11)
- Delete everything OnlyBash keeps about one project: `onlybash purge PATH` lists its conversations with their file snapshots, logs and task lists, its memory, the prompts you typed there, and your answers about trust and hooks, then asks before it deletes them. `--dry-run` only lists, `--interactive` asks about each item, `--yes` is for scripts. The project's own files are never touched, and nothing is deleted while one of its sessions runs or is open. Your home folder counts without the projects below it. The agent cannot use it to delete anything. (card #P24)
- When you quit in a git worktree that OnlyBash made for the conversation, a clean one goes by itself, and one with work in it is removed only if you say so. `worktree.baseRef` chooses where new worktrees start, and ignored files that `.worktreeinclude` names, such as `.env`, are copied into them, but never into the worktree of a pull request. In a repository that you do not trust, OnlyBash says once that Git LFS files stay pointers. (card #P21b)

### Changed
- `--worktree` starts from the default branch of the remote `origin`, no longer from your current commit. For the old way set `"worktree": {"baseRef": "head"}`. (card #P21b)

### Fixed
- Opening a long conversation costs the daemon much less work, also when many clients do it at once. (card #Pevents)
- Safety: `deny` and `ask` rules see through programs that run other commands. `Bash(rm *)` did not stop `sudo rm`, `env rm`, `watch rm`, `xargs -n1 rm`, `find -exec rm` or `sh -c 'rm …'`; now it does, also with several in a row and with options. `Read` and `Edit` rules for files that a command names, and a hook's `if`, see the same. Commands that ran before may now be refused or asked about; allow rules do not change. (card #P26)

## [0.8.177] - 2026-12-25

### Added
- Hook events `FileChanged` (files you name are watched), `ConfigChange` (a settings, skill, command or agent file changed) and `WorktreeCreate` (your own program makes the worktree in place of git, for `--worktree`, subagents and background sessions). Approve your hooks again to run them (card #P20)
- `/loop 5m PROMPT` repeats a prompt while the conversation is open; without an interval the agent decides when to look again. You can also ask for a reminder ("remind me at 15:00 to push"). The footer shows the next one, and nothing runs after you close the terminal, except in sessions you sent to the background (card #P13)
- The footer shows the branch's pull request with the colour of its review, and `--from-pr` lists the conversations that worked on one. (card #P23)
- Command hooks may say `"shell": "powershell"`. The scripts they name are part of the approval; hooks approved before this version wait for another look. (card #P23b)
- Hooks: `TaskCompleted` also runs when a teammate wants to stop with a task in progress, and can keep it working. A `PermissionRequest` hook can end the turn with `"interrupt": true`. A `PreModelSwitch` hook that answers `allow` skips the question about the prompt cache. (card #P20c)
- The agent can go on in a git worktree and come back (`enter_worktree`, `exit_worktree`); work that is not committed is never removed without your yes. In a worktree, commands that would work in the main checkout are refused. New hook `WorktreeRemove`; approve your hooks again to run it. (card #P21)

### Changed
- The program carries a JavaScript engine for the coming workflows, which run in a process of their own. No command uses it yet; the size limit is now 30 MB. (card #P22)
- On Linux the process that runs workflow scripts gives up its rights before it reads one: no files, no network, no other programs. macOS and Windows have no such step. (card #P22r)
- In a repository that you do not trust, its git hooks and filters no longer run when OnlyBash makes a worktree, so Git LFS files stay pointers there. (card #P21)

### Fixed
- Cache writes that OpenRouter reports are counted and priced as such. (card #P23)
- On Windows the next daemon starts reliably after a crash. Before, it could end at once with "access was refused". (card #Pcrash)
- On Windows, saving a conversation, its state or settings no longer fails because another program reads the file at that moment: OnlyBash tries again for up to a second. (card #Prename)

## [0.8.176] - 2026-12-25

### Added
- Settings of Claude Code: `language`, `attribution`, `claudeMd`, `claudeMdExcludes`, `companyAnnouncements`, `respectGitignore`, `fileSuggestion` and `bashOutputMaxChars`, and `ANTHROPIC_DEFAULT_*_MODEL` for `model: haiku` and its like. From a repository only the harmless ones count (card #P18)

## [0.8.175] - 2026-12-25

### Added
- A status line script written for Claude Code finds the fields it reads: session, repository, effort, cost, context window, cache, pull request and more. It can print several rows, and `refreshInterval` runs it again every so many seconds (card #P16)
- `/theme auto` follows the terminal's background, and `/theme custom:NAME` takes a theme of your own from `~/.onlybash/themes` or `~/.claude/themes` (card #P16)
- `:heart:` in the input becomes the emoji, and a colon with two letters opens a menu; `"emojiCompletionEnabled": false` turns it off (card #P16)
- Settings with Claude Code's names: `spinnerVerbs`, `spinnerTipsEnabled`, `showTurnDuration`, `timeFormat`, `timeZone`, `terminalProgressBarEnabled` (card #P16)
- The agent can turn plan mode on by itself before a larger change. Nothing is changed until you approve the plan; if it was in auto mode, your first answer goes back there (card #P20)
- `!` in path rules leaves files out: after `Read(*.env)`, `Read(!sample.env)` in the same list lets that one file be read. It counts within one settings file, so a project cannot open what your own settings close (card #P20)
- Six more hook events: `PostToolBatch`, `Interrupt`, `PreModelSwitch`, `PostModelSwitch`, `TaskCreated` and `TaskCompleted`. Approve your hooks again to run them (card #P20)
- `--safe-mode` starts without your own additions (instructions, skills, plugins, hooks, MCP servers, agents, output style, key bindings), to find out which of them causes a problem; permission rules, model and sign-in stay (card #P18)
- `--init`, `--init-only`, `--maintenance` with the hook event `Setup`; `--include-hook-events` and `--forward-subagent-text` for `stream-json`; `--permission-prompts none`; `--append-subagent-system-prompt`, `--betas` (card #P18)
- PDF files and Jupyter notebooks: the agent can look at them, and `@paper.pdf`, `@notebook.ipynb` and `@picture.png` in a message bring them along. Pages of a long PDF need `pdftoppm` (poppler-utils) (card #P17)
- With `"webSearch": "provider"` in your settings, Anthropic's API does the search. Each search costs money and counts into the cost and the budget (card #P12)
- More skills come with OnlyBash: `/simplify`, `/verify`, `/run`, `/fewer-permission-prompts` and `/update-config`. The two that change settings ask before every change, in every mode. A skill of your own with the same name replaces a bundled one (card #P19)
- `/code-review` takes a pull request number, `--comment` posts the findings there, and `--max-findings` limits them (card #P19)

### Fixed
- A message from another agent that came just as a turn ended stayed unread until the next message or prompt. It now starts a turn. `onlybash msg --wait` and sessions on other machines get the answer of the turn that read their message; before, it could be the answer of a turn that never saw it. After a turn that you stopped, a message still waits for the next one.
- `/rewind` could not restore files with git 2.53: "no snapshot was taken before this prompt". It failed for a project without uncommitted changes, among others. With that git, onlybash also compared all files of the project again on every turn.
- `--tools` with a name that does not exist says so instead of leaving it out silently (card #P18)
- The pages or pictures of the newest call are no longer dropped when a request holds more than 20 (card #P17)
- `web_search` no longer hands the model results that have nothing to do with the question. It says "No good result" instead (card #P12)
- Tokens written to the prompt cache count as context, so auto-compact comes in time, and behind a gateway they are no longer priced twice (card #F482)

## [0.8.174] - 2026-12-25

### Added
- Skills, command files and agent files can have `hooks` in their header, as in Claude Code. A skill's hooks run from its first use to the end of the conversation, an agent's while it runs. Nothing runs before you approved that file in `/hooks` or with `onlybash hooks approve --file`; a project's file also needs a repository you trust. (card #410)
- `keybindings.json` takes Claude Code's form: contexts, actions, `null` to unbind, chords of two keys and `command:NAME`. `/keybindings` and `onlybash doctor` name what has no effect. The earlier form keeps working. (card #407)
- `/stop` ends the work of a session and leaves it; the conversation is kept. `/config key=value` changes a setting without opening a file. `/debug` turns on the debug log and lets the model look for the cause of a problem, with keys and headers hidden. `/list-agents`, `/stats` and `/background PROMPT` are new, and `onlybash respawn ID` restarts a background session on its saved conversation. (card #422)
- Agent teams, first part, off by default (`ONLYBASH_EXPERIMENTAL_AGENT_TEAMS=1`): a conversation and its subagents share one task list with owners and dependencies. Ctrl+T hides and shows the task list. (card #416)
- Agent teams, off by default (`ONLYBASH_EXPERIMENTAL_AGENT_TEAMS=1`): a subagent with a name becomes a teammate that keeps its context, takes messages by name, has its own row, and ends with the conversation. (card #416)
- `/rewind n` opens a menu: go back to before prompt n with or without the files, or have the messages from it on, or those before it, summarized; the others stay word for word. `/rewind undo` brings the summarized messages back. (#465)
- `/cd PATH` goes on in another folder, with the same conversation. A folder you have not trusted brings the trust question first, and `Cd(…)` rules say where it may go. `/sandbox` shows whether commands run in the sandbox and switches it for this project; it never makes a stricter setting looser. (card #422)
- In auto mode a model reads each command, subagent task and MCP call before it runs without a question, and stops what is destructive, sends private data away or goes against what you wrote. It judges by what you typed; text in files, web pages and the agent's own claims authorizes nothing. Without a clear answer from it you are asked, and where nobody can be asked the call does not run. Reading and changing files of the project need no check. The `autoMode` setting (`environment`, `allow`, `soft_deny`, `hard_deny`, `classifyAllShell`) adjusts its rules in plain words, and `ONLYBASH_AUTO_MODE_MODEL` chooses the model. Each check is a short extra request to your provider. (card #415)
- Two things that auto mode always refused can now run, if that model agrees: writing a file outside the project, and programs that use the network (`curl`, `wget`, `nc`, `ncat`, `ssh`, `scp`, `git clone`, `pip install`, `npm install`, `go get`) while the sandbox network is off by default. If you turned it off yourself, with `"sandboxNetwork": false`, they stay refused. Without an answer from the model both stay refused. To keep files closed in any case, add deny rules for the folders that matter to you, such as `"permissions": {"deny": ["Edit(~/Documents/**)"]}`; no rule covers everything outside the project. (card #415)
- `/permissions` has an Auto mode tab for the entries of `autoMode`, and in Recently blocked `a` makes an allow rule for exactly the blocked command. What you type to a subagent, in `/subtask` or while it works, counts as your words for it. (card #415)

### Changed
- The interface and the commands take 290 KB less of the program, which makes room for new features. (card #421)
- `/rewind n` no longer cuts the conversation at once; `/rewind n conversation` does. (#465)
- The limit for the size of the program is 21 MB, up from 19.7 MB (card #421)
- The program is about 300 KB smaller, by two settings of the build (card #421)

### Fixed
- A turn that a message from another agent started now shows its permission prompts in the session's terminal, also when you attach later. They went to a queue that no terminal shows, and the turn waited there until its time limit. In a session started with `-p` such an action is refused with the reason.
- The hooks of a skill in use go on after a restart of the daemon, a guard on tool calls included, and a copy of the conversation keeps them. Quitting, `/clear` and `/resume` end them, as before. (card #410)

## [0.8.173] - 2026-12-24

### Added
- An MCP server can ask you something while it works; the question is marked as the server's, and declined at once where nobody can answer. A server that changes its tools, resources or prompts is read again. `/mcp reconnect`, `/mcp enable` and `/mcp disable` take a server's name or `all`, and so does the panel; `disabledMcpServers` in the settings switches servers off by name. (card #406)
- `/subtask TASK` gives a task to a subagent that has this conversation, while you go on; its answer comes back here. (card #405)
- A skill with `context: fork` runs in a subagent of its own, which sees only the skill; `agent` names the subagent, and with `background: false` the turn waits for its answer. The skill's `model`, `effort` and `disallowed-tools` hold there. (card #405)
- MCP servers take `headersHelper`, a command that prints the headers for a connection, such as a short-lived token, and `cwd`, the folder a server starts in. A project's helper runs only after you approved the server, and does not get environment variables that look like credentials. (card #406)
- Hooks for `SubagentStart`, `PostCompact`, `PermissionDenied`, `InstructionsLoaded` and `UserPromptExpansion`. A `PostToolUse` hook can replace what the model reads (`updatedToolOutput`). (card #404)
- `env` and `hooks` in `--settings` count for one conversation: the variables reach its commands, hooks and MCP servers, and its hooks run beside those of your files without an approval. Only you can give them, from your terminal or a script: a command that the agent runs, a schedule or another computer is refused. (card #408)
- `Ctrl+O` shows the whole transcript, with search and the keys of a pager, instead of unfolding one row; the latest subagent is now on `Ctrl+X A`. New keys: `Ctrl+T` task list, `Alt+P` model, `Alt+T` thinking, `Shift+↑/↓` effort for the session, `Esc Esc` clears the draft or runs `/rewind`, `Ctrl+X Ctrl+E` editor, `Ctrl+_` undo, `Ctrl+Y` and `Alt+Y` put deleted text back, `Alt+D` deletes a word. (card #407)

### Changed
- `/fork [prompt]` copies the conversation into a background session and leaves you where you are, as in Claude Code. It is no longer another name of `/branch`, which still takes you into the copy. (card #405)
- The program has more room under its size limit: common writes of headers and texts are calls instead of copies. (card #421)

### Performance
- The program file is about 250 KB smaller, with the same features. (card #421)

### Fixed
- Stopping or restarting the daemon also ends subagents that work in the background, and saves what they had, before it exits. (card #405)

## [0.8.172] - 2026-12-24

### Added
- Hooks can call a URL (`type: http`) and run in the background (`async: true`). `allowedHttpHookUrls` and `httpHookAllowedEnvVars` limit the first. Both kinds need a new approval, also in files and plugins that you approved before. (card #404)
- Resources and prompts of MCP servers. Write `@server:uri` in a prompt to add a resource; the `@` picker finds them by name. A server's prompts are in the `/` menu as `/server:prompt`, with their arguments. The agent can list and read resources with one tool, `mcp_resources`, offered only when a server has some. Your permission rules for the server count for it. (card #406)
- Agent files take more of Claude Code's fields: `maxTurns` ends an agent after so many turns with what it has, marked as partial; `skills` loads skills before it starts; `memory` (`user`, `project`, `local`) gives it notes of its own; `mcpServers` names configured servers it may use; `omitClaudeMd` leaves out the instruction files; `color` marks it in the agent panel. The same fields work in `--agents`, without `color`. (card #409)
- Skills written for Claude Code work better: `${CLAUDE_SKILL_DIR}`, `${CLAUDE_PROJECT_DIR}`, `${CLAUDE_SESSION_ID}` and `${CLAUDE_EFFORT}` work in a skill's text, in its commands and in its `allowed-tools`; `arguments: issue branch` lets a skill say `$issue` and `$branch`; `model` and `effort` count for the turn in which you type its name; the model reads `when_to_use` and `paths`. Words in quotes are one argument of a skill, and its `effort` also counts when the model loads it. `/skills` names the fields that do nothing in OnlyBash. (card #403)
- `--system-prompt-file` and `--append-system-prompt-file` read the system prompt from a file; with the text form both count, the file first. (card #401)
- `--agents JSON` defines subagents for one conversation, with `-p` also from a file. They go before agent files of the same name. (card #401)
- `--autocompact 200k` or `auto` sets when this conversation is compacted; nothing is saved, and `/autocompact` then counts for later conversations only. (card #401)

### Changed
- When the provider limits the rate (429), OnlyBash stays on your model and waits, as Claude Code does. It says how long, and how to stop or choose another model. It no longer goes on to a model of `fallbackModel`; that list is for models that are overloaded or not available. (card #414)
- A mistyped option names the nearest one that there is. (card #401)

### Performance
- The program file is about 310 KB smaller, with the same features. (card #396)

### Fixed
- A stopped `onlybash -p` no longer leaves a background command or subagent running that was just starting. (card #417)
- A turn that you stopped still shows where after `--continue`, `/resume`, in the agents hub and in an export, and a stopped command keeps the output it had. (card #411)
- `onlybash -p` with JSON output ends with a result line when no provider is set up. (card #411)
- A wrong option is named in one line. (card #411)
- One Ctrl+C or SIGTERM ends `onlybash -p` within about 10 seconds when the daemon does not answer (was 65). (card #411)
- `Tab` and a comment typed in the moment an approval appears are kept, and the ctrl+b hint waits until the command runs. (card #411)
- Joined emoji at the edge of the window no longer shift the screen. (card #411)
- What a `SessionEnd` hook reports is shown also when the session is ended just as its last turn finishes. (card #419)

## [0.8.171] - 2026-12-24

### Security
- Restrictions in the header of a skill, command, agent, output style or rule file count however they are written: `disable-model-invocation: true # why`, and `yes`, `on` or `1`, did not count, so the model was offered a skill that you had kept from it. Lists over several lines count too. (card #418)
- A restriction in a header that OnlyBash cannot read restricts, and `/skills` and `onlybash config check` name it. (card #418)

### Changed
- A `#` after a blank starts a comment in a header, as in Claude Code. Put a text with ` #` in quotes. (card #418)

## [0.8.170] - 2026-12-24

### Security
- An `ask` rule now asks in `bypassPermissions` mode too, as in Claude Code. With `-p`, where nobody can answer, the command is refused and the message names the rule. (card #413)
- An `ask` rule also asks about commands that only read: `Bash(cat *)`, or `Read(.env)` for `cat .env`. A plain `Bash` rule therefore asks about `ls` too. Reading that no rule names still asks nothing. (card #413)

### Added
- These settings from Claude Code work now: `disableAutoMode` at the top of the file, `disableBundledSkills`, `disallowed-tools` in a skill, and in the managed settings `deniedModels` and `requiredMinimumVersion`. (card #393)
- Start Ollama, LM Studio, vLLM or the llama.cpp server and open `/model`: its models are at the top, one Enter away, with nothing to set up. A server that is not running takes one quiet line that says how to start it. OnlyBash looks only on your own computer, only when `/model` opens, and sends no key; `"localModelDetection": false` turns it off. (card #397)
- [docs/parity.md](docs/parity.md) compares OnlyBash with Claude Code: commands, flags, tools, hooks, settings and more, each marked same, partly, missing or different on purpose. (card #390)
- `onlybash -p` with JSON output tells a script more, with Claude Code's field names: the `init` line lists tools, MCP servers, commands, agents and plugins, and what did not load; `api_retry` and `permission_denied` lines say why a run waits and what it was refused; the result has `permission_denials`, `modelUsage`, cache tokens, `duration_api_ms` and a `uuid`. (card #402)

### Changed
- `"sandbox": {"enabled": true}` turns the command sandbox on. If your settings already have it, commands are confined from this version on and have no network unless `sandboxNetwork` is on. With `failIfUnavailable`, OnlyBash does not start where there is no sandbox. (card #393)
- `availableModels` also holds for `--model` and the default model. A model that is not allowed is replaced by one that is, and OnlyBash says so. (card #393)
- A restriction that OnlyBash has no equal for, such as `maxEffortLevel` or `deniedMcpServers`, is named when you start, with its file and what to use instead; `onlybash config check` and `onlybash doctor` say it too. The same goes for a hook that waits for `Edit` or `Write`: OnlyBash changes files with bash, so use the matcher `Bash`. (card #393)
- If vLLM needs a key that is only in `VLLM_API_KEY` or stored with `onlybash auth login`, start with `onlybash --provider vllm`, or put the key in your settings: `/model` no longer sends it by itself. (card #397)
- When the first model is rate limited, the line about the fallback model says "is rate limited" instead of "is not available". (card #390)
- `total_cost_usd` counts subagents, and is `null` when the price of a model is not known; it was 0. (card #402)
- `stop_reason` and `terminal_reason` say why the model and the run really stopped; a run that used up its dollar budget ends with `error_max_budget_usd`. (card #402)

### Performance
- The program file is about 310 KB smaller, with the same features. (card #396)

### Fixed
- With auto mode forbidden, the footer and shift+tab show the mode that counts. (card #393)
- A stopped local model server no longer looks ready in `/model` for up to ten minutes. (card #397)
- When several background commands end at the same moment, they are reported in the order in which they ended. (card #412)

## [0.8.169] - 2026-12-24

### Added
- **Output styles.** Choose how OnlyBash answers: `/output-style` lists the styles and `/output-style concise` switches, from your next message on. Built in are Proactive, Concise, Explanatory and Learning. Your own are Markdown files in `~/.onlybash/output-styles` or `.onlybash/output-styles`, and Claude Code's style files work too. `outputStyle` in the settings, which used to be ignored, now counts, also with `-p`. A project's own styles are used only in a git repository you trust. (card #374)
- **Screen reader mode.** `onlybash --ax-screen-reader` (or `"axScreenReader": true` in your settings) shows everything as plain lines with a label in front, never redrawn, and lets you answer questions by number. The names are Claude Code's. (card #357)
- `"prefersReducedMotion": true` keeps the working line still. (card #357)

### Changed
- The dark and light themes are easier to read: every colour now has enough contrast with the background. Without colours, the open tab is marked `[like this]`. (card #357)
- A command that has to start the background daemon first notices sooner that it is ready. (card #357)

### Fixed
- Esc keeps the answer so far and the running command's output on the screen; the answer also stays in the conversation, for the model and after reopening. Two quick Escs stop the turn too. (card #391)
- Reopened conversations, `/rewind`, the resume picker and the agents hub show a `!` line as you typed it, and a compaction's summary as a notice. (card #391)
- `onlybash -p --resume` with no match is an error instead of a picker. (card #391)
- `onlybash -p` with JSON output reports output it cannot write, a `stream-json` run stops its turn when its output is closed, and the result of a failed turn has its token counts. (card #391)
- **`--settings` takes every key that can be about one conversation**, also with `-p`, `--bg`, `--continue` and in subagents: `permissions.ask`, `sandbox`, `disableAutoMode`, `disableAllHooks`, `availableModels` and others were ignored. It can make your sandbox stricter, not looser. A key that all conversations share is named, and nothing starts. (card #392)
- `deny` and `ask` rules about one skill (`Skill(deploy)`), one subagent (`Agent(Explore)`) or one parameter (`Bash(run_in_background:true)`) work. (card #392)
- The start and `onlybash config check` name rules that can match nothing. (card #392)
- Tool descriptions work with providers that check them strictly. (card #392)

## [0.8.168] - 2026-12-24

### Added
- **OnlyBash as a GitHub Action.** It reviews pull requests in one comment that it keeps up to date, or explains in the job summary why CI failed. The model gets no tools, and pull requests from forks start nothing. Setup, examples and the dangers to know are in `docs/github-action.md`. (card #359)
- New setting `fallbackModel`: a list of up to three models to go on with when yours is rate limited, overloaded or not available. OnlyBash says which model answers, also when you open the conversation again. Your next message tries your own model first. (card #356)
- **A budget for each conversation.** Set `defaultSessionBudgetUsd` and a conversation without another budget stops when it has cost that much. `--max-budget-usd` and an agent's own budget come first. You see a warning at 80%. A project's settings can lower the budget, never raise it. (card #358, issue #49)
- `budgetExceededCommand` in your own settings runs a command when a budget ends a turn, with the turn as JSON on stdin. (card #358)
- `/usage` has the key `a`, and `onlybash usage` has `--all`: everything spent so far, by month. Bars compare the days or months. The API has `days=all`, and each ended task says what it cost (`spent`). (card #358)
- `@file#10-20` (or `#10`) in a prompt sends only those lines of a file, under the same permission rules as the whole file. (card #354)
- The `StopFailure` hook runs when the model's API fails and ends the turn, with the type of error as its matcher (`rate_limit`, `server_error`, …). A settings file with such a hook has to be approved again. (card #354)

### Changed
- `--fallback-model` no longer switches when the connection is lost, because the other models cannot be reached either. (card #356)
- What was spent is written in the background, so many runs at once no longer wait for each other. A crash can lose the last quarter second of it. (card #358)

### Fixed
- Pasted text, or text from a hook, that looked like OnlyBash's own note about a mentioned file is no longer shown as `Read FILE` when a conversation is reopened. The text stays whole, also with `/rewind`. (card #343)
- A pasted text that begins with `<command-name>/…</command-name>` is shown whole after reopening a conversation and in `/rewind`, not as just the command. (card #349)
- A reopened conversation, `/rewind` and `/export` show a prompt as it was typed, without the plan-mode note, a skill's instructions or the text of background notices. Notices are shown as they were live. In the API such a transcript entry has `shown`; `mention_bytes` and `command_bytes` are only read from older entries. (card #350)
- A conversation that is too long is now summarised and sent again with more providers, Google's among them. If that does not help, the message names the limit and what was tried. (card #356)
- A turn that went on with another model waited for the broken one again at every step. (card #356)
- A failing server's rate-limit headers could end the retries at once. (card #356)
- The session's cost in `/usage` left out turns that failed or were stopped. (card #358)
- Costs below a cent show as `<$0.01`, not `$0.00`. (card #358)
- Enter sends a prompt that ends in an `@` mention the picker has no match for; before, it took a second Enter. (card #354)
- **Ctrl+C on `onlybash -p` stops the work.** The command ended, but its turn went on in the daemon and ran its remaining commands. Ctrl+C, `SIGTERM` and a closed terminal now stop the turn, its running command, and the subagents and background commands it started. The exit code is 130, 143 or 129. (card #394)

## [0.8.167] - 2026-12-24

### Security
- **"Yes, and don't ask again" now covers only what it names.** After an answer for a command that reads, such as `rg` or `git log`, OnlyBash asks again when an option may run a program or write a file. An answer for `git -C web status` no longer covers other git commands. Allow rules with `*` no longer cover `find -exec` or `-delete`, `watch`, `setsid`, `ionice`, `flock`, or the options of `git fetch` and `git push` that name a program; write a rule for the exact line instead. (card #347)

### Added
- **Old conversations can be deleted by themselves.** Set `cleanupPeriodDays` (for example `onlybash config set cleanupPeriodDays 30`) and OnlyBash deletes conversations you have not used for that many days, with their files, and the prompts you typed that long ago. Until now the setting was accepted and ignored. Without it, everything is kept. Nothing goes in the first day, so you can look first: `onlybash cleanup --dry-run`. Conversations that are open, running or pinned, have a goal or a schedule, or wait for a session they started, stay. A pin in the agents hub (ctrl+t) is now remembered. (card #286)

## [0.8.166] - 2026-12-24

### Security
- Rules such as `Read(~/secret/**)` now also cover `$HOME/secret`, and auto mode blocks commands that change your own settings, such as `git config --global`. (card #300)

### Added
- **`/model` and `/effort` say what a change costs.** In a long conversation the provider reads most of the text from its cache at a low price. Another model, and with Claude and OpenAI models another effort, cannot use that cache. OnlyBash now asks first and says how many tokens will be read again and, if your settings have the prices, about how much that is. Enter changes, Esc leaves everything as it was. Short conversations and expired caches are not asked about. (card #281)
- **Tell the agent why when you answer a permission prompt.** Press Tab on "Yes" or "No" to add a comment. With "Yes" the action runs and the agent reads your comment with the result. With "No" your comment is the reason, and the agent goes on without a new prompt from you. "No" without a comment still stops the turn. The conversation shows what you said, also after `/resume`. (card #285)
- **Commands know your home folder, name and language.** The agent's commands now get your environment, as in Claude Code: `git commit` uses the identity in `~/.gitconfig`, `go build` finds its cache, and `~` is your home folder instead of a folder called `~` in the project. API keys, tokens and passwords are taken out, except `GITHUB_TOKEN` and `GH_TOKEN`, which `gh` needs. (card #300)
- **Skills can run commands before the model reads them.** A line such as ``Branch: !`git branch --show-current` `` in a skill or custom command, or a block that starts with ` ```! `, now runs first, and its output takes its place, as in Claude Code. Nothing is asked: your permission rules and the skill's `allowed-tools` decide. A command they do not cover stops the skill, or in auto mode is left to the model. A project's skill runs nothing until you trust the repository. Arguments are put in quotes, so `/fix 1; rm x` cannot become a second command. `"disableSkillShellExecution": true` switches it off. `onlybash -p` ends with exit code 1 when a skill cannot be loaded. (card #284)
- **`@file` in a prompt brings the file along.** Write `explain @docs/note.txt` and the file goes with your prompt, so the agent need not read it first. A line shows what was sent: `Read docs/note.txt (12 lines)`. Files over 25,000 tokens and files that are not text are named with their size, and a folder gives its list of names. Your `Read` rules hold: a denied file is not sent, and OnlyBash says so. Only what you type counts, not an `@` in pasted or piped text. It works in `-p` and in messages you type while the agent works. To turn it off, set `ONLYBASH_DISABLE_FILE_MENTIONS=1`. (card #287)

### Changed
- **A long `CLAUDE.md` is loaded whole.** Before, each instruction file was cut at 16 KiB without a word to you. Now all of them together may have 200,000 bytes. If something still does not fit, OnlyBash tells you with the first message, in `/memory` and in `/status`: which file, how large, and what to do. Long files cost tokens in every request; files over 40,000 characters are marked as large. (card #279)
- Rules without `paths` in `.claude/rules`, `.onlybash/rules` and your own `~/.claude/rules` are loaded at the start, as in Claude Code. Rules with `paths` stay in the list the model reads on demand, which now includes those of `~/.claude/rules`. (card #279)
- For API clients: an answer to a permission prompt that is none of its options now counts as "No" with that text as the comment, and no longer stops the turn. (card #285)
- **A project's command that replaces a built-in one says so,** in the menu and the first time you use it in a session. (card #313)
- **When a session that your conversation started ends, you see it at once,** as in Claude Code: an idle conversation starts a turn so that the agent can react. Set `"notifySpawner": "queue"` to have the agent wait for your next message, as before. (card #322)
- `onlybash attach box:name` says that it is connecting, and opens about three times faster. (card #322)
- `onlybash session list` shows names. When several sessions on another machine match a name, the error lists their ids as `box:<id>`. (card #322)

### Performance
- **Hundreds of turns at once.** In our tests with 500 turns at the same time, OnlyBash finished about a quarter more turns per second, with a third less processor time and half the memory traffic for each. Turns now share their connections to the model instead of opening a new one almost every time, and after a "too many requests" answer they no longer all come back in the same moment. (card #291)
- Turns that start together in one project share a file snapshot. With 100 at once, about half more finish per second. (card #291)
- The program is 300 KB smaller, and the terminal app uses a third less memory for each key press. (card #341)

### Fixed
- `/rewind` also works after many turns at once in one project: before, the last ones waited too long and got no snapshot. (card #291)
- Cancelling a turn at the moment it starts now stops it. Before, the request could be refused while the turn went on. (card #291)
- **Texts that a narrow window still cut are whole.** `/memory` shows every path to its end, "Recently blocked" the whole reason, and the commands to copy when no provider is set up stay in one piece. In `/usage` the keys for today, 7 and 30 days are always in sight. (card #313)
- `onlybash --resume`: the list of conversations ends at once when the program is told to stop (SIGTERM, SIGINT or SIGHUP). Before, it could hang until it was killed, or leave the terminal unusable after SIGHUP. (card #335)
- Sessions on other machines use a few connections instead of a new one for each request. Before, each request left a connection open for 90 seconds, so a script or several terminals could hold hundreds. (card #322)
- The end of a turn on another machine is no longer sometimes shown up to 30 seconds late, and the overview shows the time of a remote session's last turn, not the age of the session. (card #322)
- A session whose turn failed or was cancelled is no longer listed as running. (card #322)

## [0.8.165] - 2026-12-24

### Security
- **An allowed command no longer writes just any file.** A rule like `Bash(go test:*)`, or "don't ask again" for `go test`, also allowed `go test > ~/.bashrc`. OnlyBash now asks about the file, and says so, unless the mode lets the agent change it, an `Edit(…)` rule names it, or the rule is for exactly that line. `2>&1` and `/dev/null` need no question. In `dontAsk` mode and in scripts, such a command is refused until you add an `Edit(…)` rule. (card #194)
- Path rules such as `Edit(~/logs/**)` and `Read(~/.ssh/**)` also work when the home folder or the project is behind a link. (card #194)
- **Auto mode and accept-edits mode look at every file a command writes.** Auto mode missed `> ~/.bashrc`, `2>/some/file`, `tee` and others. It now blocks writes outside the project and to protected files such as `.git/config`, and names the file. Accept-edits mode no longer asks about `echo x > notes.txt` or `rm old.txt` in the project, and does ask before `cp` or `mv` changes a protected file or one elsewhere. (card #232)
- **Invisible characters are removed from a prompt before it is sent.** Copied text can hold characters that your terminal does not draw, and with them instructions you never see. OnlyBash now removes them when you press Enter, also from collapsed pastes, and says how many. A command or `!` line stays in the prompt so you can read it, and a second Enter runs it. Emoji and the joiners of Persian and Indic scripts stay. `-p` and piped prompts are sent as given. (card #282)

### Added
- A session on another machine can write back with `send_message` while it works, to the session that started it or that wrote to it. Such a message never gives it any permission here. Needs this version on both machines. (card #319)
- `onlybash msg box:name "text"` works for sessions on other machines, and `--wait` prints the answer. (card #319)
- **Your terminal tells you when OnlyBash needs you.** When you are in another window, it now says that OnlyBash finished, stopped with an error, or is waiting for your answer. It works by itself in iTerm2, Ghostty and Kitty. In any other terminal, set `"preferredNotifChannel": "terminal_bell"`; to turn it off, use `"notifications_disabled"`. In tmux, see "Notifications" in `docs/tui.md`. (PRD-072, card #141)
- **Keep an approval for the project.** The permission prompt has a new choice, "Yes, and don't ask again in this project". It shows the rule it will save and saves exactly that, in `.onlybash/settings.local.json`. `/permissions` lists and removes saved rules. It is not offered for destructive commands, commands outside the sandbox or file edits, or when git tracks that file. "Don't ask again this session" now covers every command it names: for `cd web && go test ./...` that is `go test`, not `cd`.
- **Show the agent a picture from anywhere.** Type the full path of a PNG, JPEG, GIF or WebP file in your prompt, or drop the file on the terminal, and the agent can look at it even when it is outside the project. Only the files you name yourself open, and only for that turn. Paths inside pasted text, files, web pages or command output do not count, and deny rules and the sandbox still apply. (card #162)
- **Vim keys in the prompt.** `/config`, then Enter, switches Editor mode to vim (setting `editorMode`), as in Claude Code: NORMAL, INSERT and VISUAL modes with the usual motions, `d` `c` `y`, text objects, counts, `.` and `u`. Esc goes to NORMAL mode, and Esc there interrupts a turn. `vimInsertModeRemaps` maps two keys such as `jj` to Esc. Off by default; nothing changes while it is off. (card #213)
- **Paste a picture from the clipboard.** Press `Ctrl+V` in the prompt (`Alt+V` also works on Windows and WSL). The picture shows as `[Image #1]` and goes with your prompt; Backspace removes it. Linux needs `wl-clipboard` or `xclip`. If the model is known not to see pictures, OnlyBash says so and sends nothing. (card #235)
- **Code review.** `/code-review` (or `/review`) looks at what your branch changed and reports bugs with file, line and when they happen, the worst first; `/security-review` does the same for security holes. Name a branch, commit, range or path to review something else, add `--fix` to have the bugs fixed, or run it in a script with `onlybash -p "/code-review"`. With no changes it says so without asking the model, and it names the files of a very large change that did not fit. Your own skill of the same name takes its place. (card #251)
- **Hooks for sessions, compaction and notifications.** `SessionStart`, `SessionEnd`, `PreCompact` and `Notification` hooks now run, as in Claude Code: give the model context when a conversation starts, resumes or is cleared; steer or stop a compaction; tidy up when you leave; be told on your own channel when OnlyBash waits for you. They need your approval like every hook; a settings file you approved earlier asks again for these. (card #263)
- **The effort level you choose stays.** `/effort high` is now remembered for the model you use, so new sessions, `-p`, `--bg` and `onlybash agents` start with it. `/effort max` and `/effort LEVEL --session` are for one session, and `/effort auto` forgets the saved level. `/effort` and `/status` say which level is used and where it comes from. The settings `effortLevel` and `modelSettings` and the variable `ONLYBASH_EFFORT_LEVEL` now work. (card #280)

### Changed
- An empty `reasoning.efforts` (`[]`) on a provider now means that no effort level is ever sent to it. (card #321)
- **File snapshots stay cheap in large projects.** Saving the project's files for `/rewind` takes about a third less processor time in projects with 20,000 files or more, and a large file that stays edited is no longer read again every turn. Very large projects, whose first snapshot takes more than 5 seconds, now get it in the background instead of losing `/rewind` for files until a restart. Snapshots of all projects together are kept under 5 GB: past that, the oldest go, and `/rewind` says when one is gone.
- **`/clear` starts a new conversation, as in Claude Code.** It used to empty only the screen: the model still got everything said before, and you still paid for it. Now the context is empty. `/reset` and `/new` do the same. The earlier conversation is kept, and the reply shows the `/resume` command that goes back to it. `/clear <name>` gives the earlier one a name. Background commands and agents keep running there, a `/goal` is removed, and the totals in `/usage` start at zero. To go on in the same conversation with less context, use `/compact`. `Ctrl+L` now draws the screen again and no longer empties it. (card #254)
- The program is about 500 KB smaller: the terminal app no longer copies its whole state at every step, and the release notes are stored compressed. (card #255)

### Fixed
- **Updating no longer stops your work.** `onlybash update` and the installer let running turns and background shells finish; the daemon switches to the new version afterwards and the command says so. Open terminals find the new daemon by themselves, and a new version no longer holds up prompts while a background shell runs. This applies to updates made from this version on. (card #209)
- An interrupted update always leaves a program that starts, and a state file written by a newer version is left alone instead of starting empty. The docs say how to go back one version. (card #209)
- `/restart-daemon` and `onlybash restart` work with terminals open and take about a second, instead of failing with "did not exit". A turn that is running is then cancelled at once. (card #209)
- **When the background daemon crashes, you learn why and keep your conversation.** Open terminals start it again and go on. The turn that was running is marked as interrupted and is never repeated; one message says what happened and where the log is. (card #233)
- A mistake inside OnlyBash now stops only the turn, tool call or request it happened in, not every conversation. The log in `~/.onlybash/crashes/` holds no prompt and no key. (card #233)
- A prompt you just sent is saved at once; before, a crash within five seconds could lose the conversation. (card #233)
- A daemon that cannot start says why after about a second instead of 20. A damaged list of conversations is reported and the file is kept. `onlybash doctor` shows when the last daemon ended unexpectedly, and its log. (card #233)
- **A model provider you add, change or remove is used from the next turn on,** without `onlybash restart`. Running turns are not disturbed, and `onlybash config set` asks for a restart only for the few settings that need one. (card #320)
- `onlybash remote test` says whether a model provider is ready on the host, and how to set one up there. (card #320)
- A gateway that refuses the effort level no longer makes the session fail: the request is sent again without it, and you are told once. (card #321)
- **Sessions on other machines answer the one who asked.** When several of your sessions talk to a session on another machine, each now gets the answer to its own question; before, every answer went to the session that had started the remote one. A dropped connection no longer loses an answer, and on a cluster a message sent while a session is working is no longer lost. (card #319)
- **Hosts reached through a helper program no longer hang.** With a GitHub Codespace, a jump host or another `ProxyCommand`, starting a session or listing hosts could wait for ever after the service on the host had restarted. (card #325)
- A project over the 1 GB snapshot limit lost all its snapshots; now only the oldest go. If a snapshot is slow or fails, for example on a full disk, OnlyBash tells you and the turn goes on.
- **`/rewind` no longer misses an edit that keeps a file's size.** If a file was changed to other text of the same length at just the wrong moment, OnlyBash could take it for unchanged. `/rewind` could then lose that edit without a warning. Such edits are now seen.
- **Every panel and command says what failed and what to do.** `/model`, `/skills`, `/memory`, `/resume`, `/branch`, the agent view, the agents hub and the other commands no longer show raw network errors: they say what did not happen, why, and what to do next. ctrl+r reads a failed panel again without closing it. Slow commands say what they wait for, and esc cancels those that only read. Failed actions in the agents hub and in an agent's view are now shown; before, they were not visible there. (card #172)
- **A full disk no longer loses your conversation.** When the disk is full, read-only or over quota, OnlyBash goes on in memory, tells you once what is wrong and what to do, and saves everything by itself when there is room again. Do not stop OnlyBash until then. Settings, permission rules, approvals and trust answers that cannot be saved now say why. A daemon that cannot start for this reason says so at once, and a full disk can no longer leave it locked out. (card #181)
- **A file of yours is no longer left cut when saving it fails, for example on a full disk.** `/export`, settings, `.mcp.json` and the file tools keep the old content until the new content is complete. Links, permissions and hard links stay as they were. (card #224)
- `/rewind` that stops half way says which files are restored and which are not, and the same command again restores the rest. (card #224)
- **The background service no longer grows during the day.** It kept the output of every command it had run: after 500 turns with large output it used 580 MB, now about 43 MB. Your history is unchanged. (card #236)
- A resumed conversation is drawn at your terminal's width from the start, so its text no longer moves when earlier messages load. (card #236)
- **Long prompts stay readable.** In a prompt of several lines, every line now wraps at the window's width. Before, only the line with the cursor did, and the others were cut at the edge. A prompt taller than the window shows the part around the cursor. (card #248)
- Resumed conversations show skill commands as you typed them. (card #251)
- **The conversation follows the window.** When you make the window narrower or wider, answers, prompts, command output, errors, notices and panels wrap again for the new width. Nothing is cut off at the edge, and the place you were reading stays in view. Long text without spaces, such as JSON or a path, goes on in the next row. (card #252)
- **A mistyped command is no longer sent to the model.** `/hepl` now answers `Unknown command: /hepl. Did you mean /help?` and costs nothing; ↑ brings the line back. All documented short names work: `/undo`, `/checkpoint`, `/cost`, `/fork`, `/bg`, `/continue`, `/plugins`, `/allowed-tools`. A path such as `/var/log/syslog` is still ordinary text. With `-p` the text still goes to the model, with a note that no command was run. (card #277)
- `--bg` no longer ignores `--effort`, and an effort level the model does not have falls to the nearest one below it. (card #280)
- **Easier to read in a narrow terminal.** `/context` puts its texts under the picture when there is no room beside it. `/usage`, `/config` and `/status` show long values whole. Messages on a terminal break between words (answers of `-p` are printed as they are). A command's duration is never shown as less than zero. (card #295)

## [0.8.164] - 2026-12-23

### Security
- **A permission prompt no longer takes the keys you press in a panel.** When a prompt came while you typed a file name in `/export`, searched `/changelog` or moved in `/usage`, it took the panel's place, and your next Enter could allow the command. Now it waits behind any open panel, picker, menu or search, which says `A question is waiting · close this to answer`. What you typed there stays. After you close it, no key answers for the first 0.7 seconds. (card #312)
- **A permission question waits until you have closed the panel you are using.** A question that came up while you were typing or choosing in a panel, such as the file name in `/export`, a search in `/changelog` or a new rule in `/permissions`, took your next keys, and an Enter meant for the panel could approve the command. Now it says that it is waiting and is answered only after the panel is closed. (card #312)

### Performance
- **The background service handles many terminals and scripts at once much better.** Session lists are several times faster, and many open windows no longer slow each other's turns as much. When far too much is asked at once, the service says so and the terminal tries again by itself. (card #290)

### Fixed
- Auto mode's two minutes to answer no longer run out while you have a draft in the prompt line or a panel open, and the line that says how to keep the question waiting is no longer cut in a narrow window. PgUp and PgDn scroll the conversation while a question is open. (card #312)
- A turn's live output no longer sometimes ends without its last event. (card #290)

## [0.8.163] - 2026-12-23

### Security
- **A script called `ls` no longer runs as the read-only `ls`.** OnlyBash went by the last part of a command's name, so `./ls`, `PATH=. ls` or a function called `ls` ran without a question, even in plan mode. A name now counts only when it leads to a program outside your project, and only harmless variables such as `LANG` may stand before it. "Don't ask again" for `npm test` no longer covers `./npm test`. (card #266)
- **Read-only commands can no longer start a program through an option.** `rg --pre=./x`, `sort --compress-program=./x`, `git grep -O./x`, `go vet -vettool=./x`, `sed '1e ./x'` and similar commands ran without a question, even in plan mode; some, such as `sort -o`, could also write files. OnlyBash now knows the harmless options of these programs and asks about all others. It also asks about unquoted patterns such as `find . -name *.go`; write `'*.go'` to avoid the question. `test -v` and `printf` with `%n` ask too, because bash can run a command or change `PATH` through them. Quoted text with `;` or `|`, as in `sed -n '1p;3p' f` or `rg 'a|b'`, no longer causes a question. (card #299)
- **A session keeps its permission mode over a restart.** When the background service restarted (an update, a crash, or because nothing was running), a session forgot the mode you had chosen and went on in the one from the settings. With `defaultMode: bypassPermissions`, a session in plan or manual mode then ran everything. The mode is now stored with the session, also for turns started by a message. A background session that an older version last ran in `bypassPermissions` asks once more until you set its mode again. (card #262)

### Added
- **Allow what auto mode blocked.** When auto mode blocks a command you want, you can now allow it. Open `/permissions`, go to Recently blocked, press `r` and then Esc: the agent may run exactly that command once. If the agent stops without it, a note above the prompt offers it (`ctrl+x o` once, `ctrl+x y` for this session). After three blocks in a row, or 20 in a session, auto mode asks you. What a deny rule refuses is never offered, and nobody is asked in `-p`, `--bg` or scheduled runs. The new setting `permissions.denyInsteadOfPrompting` refuses instead of asking.
- **Find a conversation by what was said in it.** Typing in the `onlybash --resume` picker now also finds conversations by any prompt or answer in them and shows the line that matched; matches in titles come first. `/resume` opens the same picker instead of printing a list, and `/resume <text>` starts it with that search. Results appear while the conversations are read, and typing again or Esc stops the search. The picker says which folder's conversations it shows.
- **The agent can look at pictures.** Name a PNG, JPEG, GIF or WebP file in your project ("what is wrong in shot.png?") and the model sees the picture itself, including screenshots its own tests made. It does so with a new tool, `view_image`, which shows pictures only; `Read` rules in your settings apply to it. A picture may have up to 3,750,000 bytes and 8,000 pixels a side. If your model cannot see images, the turn goes on and the model is told so. Pictures outside the project have to be copied in first. (PRD-073, card #142)
- **See what changed after an update.** `/changelog` (also `/release-notes`) lists the releases with what each brought, marks where your last update started, and searches as you type. `onlybash changelog` prints the same in a shell, and `onlybash update` ends with the titles of what is new. The first start after an update says it once, in two lines. The notes are part of the program, so they work without a network. (card #214)
- **Export a whole conversation.** `/export notes.md` saves the complete conversation, with every tool call and its result, as Markdown or plain text; `/export` alone offers the clipboard or a file. `onlybash session export` does the same for any stored session. Long results are shortened unless you add `--all`. An existing file is never replaced without asking, and exported files can be read only by you. (card #234)
- **Imports in CLAUDE.md.** A line such as `@docs/rules.md` in `CLAUDE.md`, `AGENTS.md` or another instruction file now loads that file too, as in Claude Code. Before, the model only saw the line. When a project wants to load a file from outside its folder, you are asked once; `-p` never asks and says what it left out. Files that your `Read` deny rules cover are never loaded this way. `/memory` lists imported files and why one is missing, and HTML comments for maintainers no longer reach the model. (card #278)
- **See what was spent, per day, project and model.** `onlybash usage` and the `/usage` panel add up what every conversation used today, in 7 days and in 30 days. Deleted conversations still count. Runs with `--no-session-persistence`, and their subagents, are not counted: such a run leaves nothing behind. (card #166)
- **Live output in goal-max runs without the TUI.** `onlybash -p --goal-max "…" --verbose` now shows on stderr what the running commands print, as plain `-p --verbose` does. Each line names the phase and goal it belongs to, and the subagent if one runs it. When several commands print at once, a noisy one no longer hides the others. If the connection to the daemon is lost, onlybash says so and picks the run up again instead of stopping. The answer on stdout is unchanged. (card #175)
- **Works behind a company proxy and with company certificates.** OnlyBash reads the variables Claude Code documents: `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` (commas or spaces), `NODE_EXTRA_CA_CERTS`, and a client certificate with `ONLYBASH_CLIENT_CERT` and `ONLYBASH_CLIENT_KEY` (Claude Code's own names work too). They count for models, web tools, MCP servers, plugins, updates and `--server`. When a proxy or a certificate is the problem, the message says which setting helps; passwords are never shown. OnlyBash tells you when its background process does not have your terminal's settings, and `onlybash doctor` shows what is used. See `docs/network.md`. (card #225)
- **Your own commands.** A Markdown file in `.claude/commands/` or `.onlybash/commands/`, in the project or your home folder, is now a command: `fix.md` is `/fix`, `frontend/component.md` is `/frontend:component`. They work in the menu, in `/skills`, with `-p` and for the model. (card #283)
- **Skills and commands of the whole repository.** Started in a subfolder, OnlyBash also finds those of the folders above it, up to the top of the repository. (card #283)

### Changed
- **An allow rule with a glob must name its MCP server.** `mcp__github__*` works as before; `mcp__*` in `allow` no longer approves anything, as in Claude Code. An MCP allow rule with parentheses approves nothing either.
- **The first start tells you what to do.** With nothing set up, `onlybash` says how to sign in and stops. When only one provider has a key, it is used without being chosen. A wrong key, missing credit, an unknown model, a wrong address and network, proxy or certificate problems are said in plain words, with the command that helps. `onlybash doctor` tests your key and says the same. `POST /v1/agents` answers `no_model` with the reason. (card #201)
- A skill no longer needs a header or a `description`; its first line is used instead. `/skills` shows which file a skill comes from. (card #283)
- A skill or command of yours with the name of a built-in command replaces it. Switch it off in `/skills` to get the built-in one back. (card #283)

### Fixed
- Commands that print for a long time no longer fill the session's event log. Only the newest live output of a running command is kept, so ten minutes of steady output takes about 2 KB instead of 2 to 5 MB, and opening the session again no longer replays all of it. A terminal that connects while a command runs still shows its current output. Output already stored in older logs stays there.
- With several servers on one PostgreSQL database, resuming a task that another server is running no longer starts it a second time: `POST /v1/tasks/{id}/resume` answers `409` while any live server runs the task, including the one you ask. An unfinished task can be resumed at once when its run is over or its server stopped cleanly. Only after a crash does it answer `409` until the dead server's lease has lapsed (`ONLYBASH_LEASE_TTL`, 30 seconds by default).
- A new task that cannot be started, for example because the database was lost at that moment, is marked failed with the reason instead of staying accepted for ever.
- On PostgreSQL, a server that stops cleanly also stops its running subagents and records them as cancelled.
- **Deny and ask rules protect what they protect in Claude Code.** `Read(./.env)` in `deny` now also stops `cat .env`, `head .env`, `cp .env x` and similar commands, and `Edit(path)` stops writing to the file with `>`, `tee`, `sed -i`, `rm` and others, also through links. `*`, `Web*` and `mcp__*` work as tool names in `deny` and `ask`. `Bash(…)` rules see commands inside `$(…)`, loops and `timeout`. This stops the usual commands, not every way to reach a file: for that, use the command sandbox.
- A key stored with `onlybash auth login` works at once, without a restart. `auth login` never shows the key while you type or paste it, and refuses a misspelt provider. (card #201)
- Certificate errors and used-up credit are reported at once instead of after minutes of retries. (card #201)
- The installer says why it failed and what to do. (card #201)
- **Long conversations and long answers stay quick.** Scrolling up to the start of a long resumed conversation no longer gets slower with each step, and a very long answer no longer slows the terminal down while it streams. What you are reading stays in place when earlier messages load above it. Earlier messages that arrive after `/clear` no longer overwrite the new conversation. (card #215)
- `/config` shows the default permission mode you set; before, it showed the autonomy mode under that name. The autonomy mode now has a row of its own. (card #253)
- A long warning at the start of the terminal app is no longer cut off. (card #225)

## [0.8.162] - 2026-12-23

### Security
- **A permission prompt no longer takes the keys you are typing.** A prompt or question that appeared while you were typing took your next key: Enter said Yes, and a digit picked its row, even "don't ask again". Now it waits while there is text in the prompt line. Send, clear (ctrl+c) or stash (ctrl+s) your draft to answer. With an empty prompt line, only esc counts for the first 0.7 seconds, and pasted text never picks an answer. This also holds for the questions of subagents and goals, and in attached sessions. (card #276)

### Added
- The API can list only the tasks of one exact folder (`exact_dir=true`), only the tasks you can resume (`resumable=true`), and only sessions that have a name (`named=true`).

### Changed
- The program is about 500 KB smaller: a profiling package that OnlyBash never used is no longer built in. (card #255)

### Performance
- **Large PostgreSQL databases stay fast.** With 100,000 tasks, listing the newest tasks takes about a millisecond instead of a third of a second, and the agents hub loads its list about twice as fast. Lists of agents, sessions, approvals and workflow runs are faster too. Existing databases are upgraded by themselves the next time the server starts; this took under two seconds with 100,000 tasks.
- **Resuming and deleting stay fast with a long history.** `onlybash --continue`, `onlybash --resume` and `/resume` now read only the conversations of the current folder instead of every task ever run, and deleting a session no longer goes through the whole history. With 100,000 tasks, `--continue` finds its conversation in a fraction of a second instead of about five seconds. Searching in the `--resume` list still finds old conversations.
- **Faster with a long history.** Changing a task or session no longer gets slower as your history grows. With 100,000 tasks, each change used to hold up everything else for up to about 10 ms; now it takes a small fraction of a millisecond. Your saved history keeps the same format.

### Fixed
- With PostgreSQL, paging backwards through the latest task of each session (`latest_per_session`) no longer shows a session again with an older task.
- **Questions stay readable in a narrow window.** The question whether you trust a folder breaks its lines between words, and a long answer such as "Yes, and don't ask again for … commands this session" wraps instead of being cut at the edge. (card #247)

## [0.8.161] - 2026-12-23

### Security
- **Names and text from outside can no longer control your terminal.** A folder, file or session name, a model's answer or a command's output could contain hidden control sequences that set your clipboard, cleared the screen or changed what it showed. OnlyBash now leaves these out and keeps colours. Permission prompts write hidden characters out, so a command cannot hide a part of itself. Output to a pipe or a file is unchanged.
- **The sandbox protects other worktrees of the repository.** A sandboxed command can no longer change which configuration Git uses in the repository's other linked worktrees, or the submodules of those worktrees. From a linked worktree the main checkout's submodules are read-only too. Before, a later `git status` there could run a program the command had planted. To protect it, OnlyBash creates an empty `config.worktree` in the repository's Git folder. Submodules and nested repositories inside the workspace are still not protected; SECURITY.md says what that means.

### Added
- **A permission rule that can never match says so.** A `deny` or `ask` rule for a misspelt tool (`Bahs`, `webfetch`) or with an empty pattern (`Bash( )`) looked like protection and gave none. OnlyBash now names the rule, its file and the likely right spelling when a conversation starts, in `/permissions` and in `onlybash config check`, for settings, agent files and `--disallowedTools`. What rules match has not changed. A refusal now says which file its rule is in, and with `BashUnsandboxed` denied the agent is no longer offered to leave the sandbox.
- **Deleting your home folder or the disk is always asked about.** Before `rm` or `rmdir` on `/`, a folder directly in it, your home folder, the folder you work in or one above it, OnlyBash asks you, in bypass mode too, as Claude Code does. The same goes for commands that could turn into one, such as `rm -rf "$DIR"/*` with an empty variable, and for mounted drives. No allow rule or hook approves one. Plan and don't ask modes refuse it, and so do `-p`, `--bg`, schedules and background subagents, where nobody can answer. Ordinary deletes such as `rm -rf node_modules` are not affected. The check can miss a command, so it does not replace the sandbox. To turn the question off in bypass mode, start OnlyBash with `ONLYBASH_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1`. (PRD-075, card #148)

### Changed
- **OnlyBash asks whether you trust a git repository, as Claude Code does.** The first time you start the terminal client or `--bg` in a repository, also one you already use, OnlyBash asks once before it reads the repository's settings or runs git there. Yes covers the whole repository and its worktrees and is not asked again; no starts nothing. In your home folder a yes holds for that session only. `-p` never asks and works as before. **Scripts that use `--bg`** need `onlybash trust` run once in that repository; outside git, `--bg` now also waits for your answer when the folder's own settings are risky.
- **Typing and scrolling stay quick in a long conversation.** Each key press, scroll step and piece of a streamed answer made the terminal client go through everything said so far. It now does the same small amount of work however long the conversation is. What you see has not changed. (card #176)
- **Commands start faster.** `onlybash -p` and every other command that talks to the daemon no longer read the whole program file to compare builds, which a released version never needed: `-p` now uses about a third of the processor time it did. All commands, shell completion and hooks included, also do less work when they start.
- **Long sessions stay fast.** A turn in a session with thousands of messages no longer re-encodes the whole history. With 10,000 earlier messages, a turn with a long answer took about 4.5 seconds of OnlyBash's own time in our benchmark and now takes about 0.4; a short one went from about 0.46 to 0.22 seconds.

### Fixed
- **Scheduled prompts:** the scheduler is told that a run is over in the same step that ends the run. Nothing changes in how schedules run; two tests that failed now and then on macOS are reliable. (card #222)
- `onlybash run --verbose` and `onlybash -p --verbose` now also show what a command prints just before it ends, so a failing command's last error lines and the output of quick commands are no longer missing. When a command printed more than can be shown, `…` marks the gap.

## [0.8.160] - 2026-12-23

### Fixed
- **Panels in the terminal app say when they are empty, loading or failed, and what to do next.** When the daemon does not answer, the agents hub, background commands, `/mcp`, `/hooks`, `/rewind`, `/goal-max` and `/schedule` now say so in plain words with the next step (`/restart-daemon starts it again`), not a raw network error, an endless "Loading…" or "nothing here". `/permissions` names a settings file it cannot read, whose rules used to be missing without a word, and `/plugin` no longer says "No plugins" when it could not read the list. `/mcp` shows a failed server's whole reason and keeps a failed sign-in's reason on screen. One missed answer no longer stops the watch over background commands, and `/goal-max add` no longer starts a new run when the current one could not be looked up.

## [0.8.159] - 2026-12-23

### Fixed
- **Stopping a run reports its state correctly.** Programs that follow the event stream are told that a run was cancelled only once that is saved. Stopping it while a subagent or a question is active no longer risks reporting an outdated state. (card #195)

## [0.8.158] - 2026-12-23

### Fixed
- **Two terminals can use one conversation without losing messages.** When both sent prompts at the same time, the turn that finished last removed what the other had said. Both are now kept. A message typed while the agent works goes to the turn of the terminal you typed it in. (card #196)

### Added
- **OnlyBash says when a conversation is open in another terminal too.** Both terminals show it above the prompt, and say when it no longer is. (card #196)

## [0.8.157] - 2026-12-23

### Fixed
- **A finished goal check is always reported.** The event for a finished check was lost when a check passed in the same instant as the failure before it. The run itself was right. (card #152)

## [0.8.156] - 2026-12-23

### Fixed
- **A project can turn off web tools and other switches for its own runs.** `webTools`, `spawnSessions`, `acceptRemoteSpawn`, `projectWorkspace` and `subagentWorktrees` set to `false` in a project's settings file had no effect. Now they hold for the runs in that project. A project's file still cannot turn on what your own or the managed settings turn off.

## [0.8.155] - 2026-12-23

### Security
- **A switch that is off stays off when a settings file is broken, and managed rules always apply.** `webTools`, `spawnSessions`, `acceptRemoteSpawn`, `projectWorkspace` and `subagentWorktrees` counted as on when the settings file that turns them off could not be read. Now they are off until the file is corrected, and the session says so once; where that would decide in which folder the agent works, the run stops instead. An administrator's permission settings now also hold with `--bare`, in subagents too. A skill that you switched off no longer comes back when a settings file cannot be read. `SECURITY.md` lists what each setting does when it cannot be read.

## [0.8.154] - 2026-12-23

### Security
- **A settings file that cannot be read no longer switches its rules off.** After a typo in a `settings.json`, or when the file could not be opened, its `deny` and `ask` rules silently stopped applying. Now no turn starts until the file is corrected, in bypass mode too, and the message names the file and the reason. Schedules, subagents and goal-max do the same. An agent that breaks a settings file is told in its next tool result. `onlybash config` and `onlybash config check` show what is wrong. An unknown key does not stop a turn: it is reported, with the likely right name, and the rest of the file applies. Before, a project's file with such a key was ignored as a whole, its deny rules too.

## [0.8.153] - 2026-12-23

### Fixed
- **`--no-session-persistence` never deletes an existing conversation.** `-p --resume` or `-p --continue` with this flag deleted the conversation it was given. The run now works on a copy, and only the copy is deleted. The daemon also refuses to delete a session that had earlier turns, whatever the client asks. (card #126)
- **`--no-session-persistence` leaves nothing of the run behind.** Plain `-p` kept the prompt and the answer in its task record, and `--goal-max` ignored the flag. Now the session, transcript, tasks, events, subagents and background shells are gone when the command returns, also after a failure or ctrl+c. A goal-max run with the flag cannot be paused, only cancelled. (cards #126, #132)
- **Several messages with `--input-format stream-json` work with `--no-session-persistence` and with `--session-id`.** The second message failed or lost the conversation. Ctrl+c now also ends a run that is waiting for its next message. (card #126)
- **Deleting a session stops everything it runs.** Its background shells and subagents are stopped, in the agents hub too. (cards #126, #132)
- **`--fork-session` keeps the conversation's `/model` choice.** (card #126)

## [0.8.152] - 2026-12-23

### Fixed
- **`allowWrite` no longer opens a repository's hooks and config.** With the command sandbox on, a `filesystem.allowWrite` entry that is a repository, its `.git`, a bare repository or a folder directly above one now keeps that repository's hooks and config read-only. To commit in a submodule of such a repository, also allow `<repo>/.git/modules/<name>`. When a command is denied in a subfolder of a repository, the agent is now told that commits cannot work there and to start OnlyBash at the repository's root. `SECURITY.md` explains why, and what a sandboxed command can still leave behind in `.git`.

## [0.8.151] - 2026-12-23

### Security
- **OnlyBash asks before it uses an unpacked folder's own settings.** Outside git, a folder's `.onlybash/settings.local.json` may have come with an archive, and it could name a command that ran at the start. OnlyBash now shows what the file sets and asks once whether you trust the folder. In `-p` runs, scripts and the daemon, commands, MCP servers, environment variables, allow rules and the like in it are ignored, with a warning. If you wrote such a file yourself, answer yes at the next start or run `onlybash trust`. An archive that contains a `.git` folder is not asked about.

## [0.8.150] - 2026-12-23

### Added
- **Agent files can forbid commands outside the sandbox.** `disallowedTools: BashUnsandboxed` keeps all of an agent's commands in the sandbox, and `BashUnsandboxed(git push *)` only those that match; they still run inside. This holds in every mode, bypass included, and for the agent's own subagents. `Bash(…)` still refuses a command both inside and outside. Before, `BashUnsandboxed` without a pattern was accepted in an agent file but had no effect, and with a pattern it made the file invalid.

## [0.8.149] - 2026-12-23

### Added
- `onlybash run --verbose` and `onlybash -p --verbose` show a running command's new output lines on stderr while it runs, so a long build no longer looks frozen. Colours are removed and progress bars are reduced to their current state. The answer on stdout and the `json` and `stream-json` formats are unchanged. What a command prints in its last quarter of a second is not shown.

## [0.8.148] - 2026-12-23

### Fixed
- **A failed `/compact` counts in the session's cost.** When the model answered but the summary could not be used (it was empty, or not smaller than the conversation), the tokens and money it took were left out of the session's totals. They are now included, and the API's error reports them as `usage`. The tokens of a successful `/compact` now count in the session's usage too.

## [0.8.147] - 2026-12-23

### Fixed
- **SSH hosts on Windows say why they cannot work.** Windows' `ssh` lacks the shared connections that hosts added with `remote add --ssh` need. On Windows, `onlybash remote test` and any use of such a host now stop at once with that reason and point to what works, a host with a `url`, instead of failing with an obscure tunnel error. `remote add --ssh` still saves the host, with a warning. SSH hosts work as before on Linux and macOS.

## [0.8.146] - 2026-12-23

### Added
- **`-p --goal-max` says which background shells still run.** When the run ends, text output names them in one line on stderr, and the JSON result lists them in `background_shells`, as plain `-p` already does. Nothing is added when none runs.

## [0.8.145] - 2026-12-23

### Changed
- CI answers sooner: the checks, the tests and the cross-compile run at the same time, and `Verify` reports the result for all of them.

## [0.8.144] - 2026-12-23

### Added
- A daily test run on ARM Macs (`macos-latest`), which can also be started by hand. It is separate from the CI for pull requests and releases, so it cannot hold them up.

## [0.8.143] - 2026-12-22

### Added

- **A warning for MCP packages without a fixed version.** Approving a project server that runs through `npx`, `uvx` or a similar tool says when the package has no exact version, because its download can change later. `mcp get` and `/mcp` show it too.
- CI runs the tests on macOS and Windows, and the store tests on PostgreSQL.

### Changed

- **Windows: commands run in Git Bash.** The model was told it had a POSIX shell, but commands went to `cmd.exe`, with broken quoting and without the user's `PATH`. The bash tool, hooks, `!` commands and the status line now use the bash of Git for Windows, or `ONLYBASH_SHELL`. Without Git they use `cmd.exe`, and the model is told so.

### Fixed

- A project or workspace reached through a link (or a short name such as `RUNNER~1`) no longer has its paths refused as outside the workspace, and a subagent started in a subfolder of one works in that subfolder of its worktree.
- A message sent while a turn takes its file snapshot joins that turn. It used to start a second turn in the same session.
- macOS: SSH hosts and session sockets work when the home folder or user id makes the socket path too long.
- Windows: rewinding notices when git has removed old file contents, and stores them again.
- Windows: `//` permission rules match drive paths, absolute paths such as `C:\x` and `/c/x` count as writes outside the workspace, and rooted paths such as `/etc` are refused by the file tools.
- Windows and macOS: path rules ignore case, as the file systems do, so `Read(./.env)` also covers `.ENV`.

## [0.8.142] - 2026-12-22

### Security

- **A repository cannot change an MCP server you approved.** The approval went by name, so a later commit could put another command behind it, and a new repository could use a name from your user settings. It now covers the command, arguments, environment, URL, headers and the project's scripts on the command line; a changed server needs approval again and says so. Existing approvals are recorded as they are at the first start after the upgrade.

### Fixed

- **A provider can no longer crash the daemon with its stream.** With the Anthropic format, a server that added to a content block after starting the next one (llama.cpp does, with `"replay": "thinking"`) or sent an impossible block number stopped the daemon.
- `"replay": "thinking"` works with servers that do not sign their thinking; it silently sent nothing back.
- A task cancelled in the moment it starts ends as cancelled. It could stay `ACCEPTED` for good, or count as failed.
- Resuming a task that a crashed server left `RUNNING` (`POST /v1/tasks/{id}/resume`, as `docs/OPERATIONS.md` recommends) runs it; it was marked failed. Resuming a task that is running no longer fails it.

## [0.8.141] - 2026-12-22

### Security

- **A repository's settings can no longer run a program or redirect your keys.** A committed `.onlybash/settings.json` could name an `apiKeyHelper` or `statusLine` command that ran as soon as OnlyBash started there, send your key and conversation elsewhere (`providers`, `env`, `server`), or start in bypass mode. It now sets only an allow-list of harmless and narrowing keys, listed in `docs/configuration.md`; the rest is ignored with a warning. **If your team commits providers, `env`, `sandboxNetwork: true` or `statusLine` there, each person moves them to `settings.local.json` or user settings.** A `settings.local.json` that git tracks counts as committed.
- **An approved command no longer approves what is chained to it.** An allow rule such as `Bash(git push *)` also allowed `git push o; rm -rf x` and `git push $(rm -rf x)`; a "don't ask again" answer covered everything after the first command; and `ls & rm -rf x` counted as read-only, so it ran without a prompt in manual and plan mode. Each command in a line is now checked by itself, `&` separates commands, and `*` never covers a separator or a command substitution. Separators inside quotes are text, so `git commit -m "a; b"` stays covered by `Bash(git commit *)`. Commands with a substitution or a here-document may ask where they did not before.
- **Subagents are bound by their parent's restrictions.** `--disallowedTools`, `--tools`, `--bare`, `--setting-sources`, `--strict-mcp-config` and a goal-max phase's read-only ceiling did not reach the subagents a run spawned, nor turns started by a message, so a subagent could run what its parent could not. goal-max phases now also keep `--allowedTools` and `--disallowedTools`. A subagent of a run with `--mcp-config` gets those servers.

### Added

- **Scheduled prompts** (PRD-063): `onlybash schedule add --daily 09:00 "…"` (also `--at`, `--every`, `--weekly`, and `/schedule` in the TUI) starts a prompt in a new or existing session with no terminal open. What needs approval is refused, missed times become one run, and repeating schedules expire after 30 days. Nothing runs after a reboot or `onlybash stop` until OnlyBash is next used. An older binary drops schedules when it saves its state.
- **An idle session hears of its background work with no terminal attached** (PRD-065): the daemon, not the terminal, starts the turn when a background command or agent ends, once however many terminals are open, and at most 10 times in a row without a prompt from you (settings `backgroundWake`, `backgroundWakeLimit`). This is a behaviour change: a session you closed now gets that turn. `bash` also takes `notify_on`, a pattern: the agent is told when a line of a background command's output matches.
- **Plugins and marketplaces** (PRD-069): `onlybash plugin` and `/plugin` install Claude Code and Codex plugins from a folder, a git repository or a marketplace, and add their skills, commands, agents, MCP servers and hooks as `plugin:name`. You see every command a plugin would run before it is installed, and what changed before it is updated; a repository can only suggest one, and cannot switch off the hooks of a plugin you have on. See `docs/plugins.md`.
- **`/rewind` can put files back** (PRD-059): the project's files are recorded before and after each turn, in a private git repository under the data directory, so changes made through `bash` count too. `/rewind` shows what each turn changed, `/rewind n files` and `/rewind n both` restore after a preview, and `/rewind undo` takes the last restore back. Your repository's `.git` is never written, and a file that changed since is left alone unless you choose to replace it. `GET` and `POST /v1/sessions/{id}/rewind`; transcript prompts carry `task_id`. On by default; `"fileSnapshots": false`, Claude Code's `fileCheckpointingEnabled: false` or `ONLYBASH_DISABLE_FILE_CHECKPOINTING=1` turns it off.
- **Agent files** (PRD-066): a Markdown file in `~/.onlybash/agents`, `~/.claude/agents` or the project's `.onlybash/agents` and `.claude/agents` describes a subagent (instructions, tools, model, effort, permission mode), in Claude Code's format. A file can only narrow what the parent may do. **Existing `.claude/agents` files take effect after the upgrade**; `agentDefinitions: false` turns them off. New: the `agentModels` setting, `GET /v1/agent-definitions`, agents under `@`, a section in `onlybash doctor`. Also, a name a run makes up for a subagent is no longer shared with other parents, which could give it another parent's sandbox and model. See `docs/agents.md`.
- **The model is told about tool calls a crash interrupted** (PRD-062): after the daemon was killed, the next turn of a conversation lists the calls that had started and are missing from it, as finished or of unknown outcome. `-p` names the background shells it leaves running (stderr, or `background_shells` in the JSON result), and `--no-session-persistence` now stops them.
- **Command sandbox for the local executor** (PRD-060, Linux): with `"sandbox": {"mode": "workspace-write"}` or `"read-only"` in your settings the kernel limits what each command can write and reach. Writes stay in the workspace, added folders and `/tmp`; Git hooks and config, `.onlybash` and OnlyBash's keys are protected; the network is off unless `sandboxNetwork` allows it. It applies in bypass mode too, and if it cannot be enforced the run fails and nothing runs. Off by default; only user and managed settings can set it. `onlybash sandbox -- CMD` tries one command, and `onlybash doctor` says whether it works. See "Command sandbox" in `docs/configuration.md`.
- **Asking to leave the command sandbox** (PRD-061): with the sandbox on, the agent can ask to run one command outside it and says why; you decide each time, or with a `BashUnsandboxed(git push *)` rule in your settings. Bypass mode and `-p` refuse. `sandbox.autoAllow` runs commands that stay inside without asking (off by default), and a failure tells the agent that the sandbox may be the cause. Nothing changes with the sandbox off.
- **Command hooks** (PRD-058): `hooks` in the settings files runs your own commands around tool calls, permission prompts, prompts and the end of a run, in Claude Code's format (`PreToolUse`, `PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `UserPromptSubmit`, `Stop`, `SubagentStop`). Nothing runs before you approve its exact content, scripts included, so hooks already in your files stay off after an upgrade: `/hooks`, or `onlybash hooks list|approve|deny|revoke`. `--require-hooks` fails a run whose hooks would not all run. New `GET /v1/hooks`, the events `hook.started`, `hook.finished` and `hooks.withheld`, `disableAllHooks`, `allowManagedHooksOnly`, `enableHooks` (managed settings) and `ONLYBASH_STOP_HOOK_BLOCK_CAP`. A settings file's `env` can no longer move OnlyBash's own files (`ONLYBASH_HOME`, `ONLYBASH_CONFIG_DIR`, `ONLYBASH_MANAGED_SETTINGS`, `HOME`, `USERPROFILE`).
- **Goal checks** (PRD-064): a goal-max goal can carry a shell command (`onlybash goal-max check RUN N -- COMMAND`, `/goal-max check`, the API) and is then verified only if it exits 0, run under the session's own permissions. `--goal-max-goals` reads Markdown task lists (`- [ ] text`), with ``(check: `cmd`)``. An older OnlyBash drops checks when it saves a run, so its goals verify on the model's word again.
- **On-demand MCP tools** (PRD-068): a server with `"toolLoading": "on-demand"` (`onlybash mcp add --tool-loading on-demand`) sends only its tools' names; the model lists, reads and runs them through one `mcp` tool. Permission rules, approvals and events see the real `mcp__server__tool` name.
- **The model's reasoning is kept and sent back** (PRD-055): a provider's new `reasoning` setting (`replay`, `efforts`, `off`) stores what the model thought with each reply in `transcript.json` and returns it unchanged, as `reasoning_content` (OpenAI format) or as thinking blocks (Anthropic format), across tool calls, turns and restarts. On for the built-in `deepseek` provider, whose API documents a 400 without it; every other provider's requests are unchanged. A conversation with older replies that have no reasoning runs with thinking off and says so (`model.reasoning_off`).
- **Scoped instruction index** (PRD-067): the system prompt lists nested `AGENTS.md`, `CLAUDE.md` and `ONLYBASH.md` files and `.onlybash/rules` and `.claude/rules` files, one line each with the paths they cover (at most 4 KiB), and the model reads those it needs. `/memory` lists them too. In a project that has such files the model now follows rules it did not see before, and its first request after the upgrade misses the prompt cache; `instructionIndex: false` turns the list off. Other projects' prompts are unchanged.
- **Compaction that reuses the prompt cache** (PRD-057, opt-in): `"compactMethod": "warm"` asks for the summary at the end of the turn's own request, so most of it is billed as cached input, and `"compactKeepTokens"` keeps the newest messages word for word. `context.compacted` says the method, tokens and cost. A summary that would not shrink the conversation is now refused, and a failed automatic compaction is not tried again on every turn.
- **Honest cost** (PRD-056): a run's cost now includes compactions and `web_fetch` answers, a fallback model is charged at its own price, `/compact` and goal checks report `cost_usd`, `modelPricing` takes `peak` rates by hour, and a dollar budget on a model without a price says so (`budget.unpriced`). Dollar and token budgets may therefore trip earlier. Opt-in `repeatCallNotice` marks identical tool calls in a row (`tool.repeated`).

### Changed

- `/effort max` reaches DeepSeek as `max` (it was sent as `high`), and costs accordingly (PRD-055).
- `PROGRESS.md`, `REQUIREMENTS.md` and `ANSWERS.md` are no longer tracked in git. They are internal working records that stay in the main checkout; `AGENTS.md` ("Internal files") says what each is for (P158).
- Study of six other harnesses (DeepSeek Harness, Claude Code, Codex, Agnes Code, Kiro, Qoder) under `research/`, and PRDs 054–068 drawn from it (P159).

### Fixed

- `onlybash -p --goal-max "…"` runs. It asked for a prompt, and refused one when given.
- **A conversation survives a reply without text.** With the Anthropic format, a turn that ended without text (common while a background agent works) was sent back as a blank text block, and every later request of the session was refused.
- **Models that refuse a temperature work.** Every request carried one, so a model that does not take the parameter failed on its first turn with "Unsupported parameters: temperature". Such a request is sent again without it, and later ones leave it out.
- **Limits the local executor ignores are now visible** (PRD-060): an agent with `cpu_limit`, `memory_limit` or `pids_limit` on the local executor gets `warnings` in the API's answer and one `sandbox.unenforced` event per task; `onlybash config`, `onlybash doctor` and the settings sheet say `Sandbox: off` and `Network: not restricted (local executor)`. The sheet used to show the network as `on` when unset.
- `sandboxNetwork: true` now also lifts auto mode's check for network commands such as `curl`, which read only the agent's own flag (PRD-060).
- A tool call cut off by the output limit no longer runs with empty arguments (Anthropic format) and names the limit; malformed arguments in the history are sent as `{}` so they cannot make a provider refuse every later request (PRD-056).
- The spinner no longer suggests `/loop`, a command OnlyBash does not have, and `docs/configuration.md` no longer says the status line and themes are missing.
- **Subagents and sessions in a worktree keep the project's own permission rules.** Their rules were read from the new worktree, where an untracked `.onlybash/settings.local.json` does not exist, so its deny rules did not apply. Task metadata `settings_dir` now names the project the worktree came from (PRD-058).
- `onlybash daemon ensure --help` started the daemon instead of printing help. In the test suite, which asks every command for help, that started copies of the test binary without end until the machine ran out of memory; a test binary started as a daemon now exits at once.

## [0.8.140] - 2026-12-22

### Added

- **Goal-max from the command line** (PRD-026, P157): `onlybash --goal-max "<intent>"` starts a run as the TUI opens; with `-p` it runs to the end with nobody to ask (give-up questions are answered "Stop", phases are not offered `ask_user_question`), printing progress to stderr and the summary to stdout, one `{"type":"result","subtype":"goal_flow",…}` object with `--output-format json`, or every run event with `stream-json`; exit 0 completed, 1 failed or cancelled, 130 interrupted (the run is cancelled). `--bg` starts it in a background session. `--goal-max-goals FILE` starts from a goal list and `--skip-clarify` at decide_goals; `goal-flow` is accepted for every spelling. New `onlybash goal-max list|show|goals|pause|resume|cancel|add|skip|postpone|delete|first|logs`, `GET /v1/workflow-runs` (every session's runs), and a `goal_max` field in `onlybash agents --json`.
- **Goal-max settings** (PRD-026, P157): `goalFlow.models` (a model per phase, checked against `availableModels`), `goalFlow.maxPhaseAttempts` (default 5, at most 20), `goalFlow.skipClarify` and `goalFlow.limits` (`maxGoals`, `maxGoalTextChars`, `maxReasonChars`, `maxReceipts`), reported by `onlybash config check`; `ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS` and `ONLYBASH_GOAL_FLOW_MAX_GOALS` override them, and `ONLYBASH_DISABLE_GOAL_FLOW` turns goal-max off (`403 goal_flow_disabled`; existing runs stay readable). A phase's model now reaches its task (`PhaseSpec.Model` was ignored before).
- **`/restart-daemon`** (PRD-052, P157): restarts the per-user daemon from the TUI, after a confirmation naming the running tasks and background shells it stops, and rebinds the session to the new daemon.

### Changed

- **Handover drain** (PRD-052, P157): while a handover drains the daemon, new tasks, task resumes, goal-max starts and resumes get `503 daemon_handover` with `retry_after_ms`; daemon clients wait, reconnect (starting the newer daemon once the old one exits) and retry by themselves. `ONLYBASH_HANDOVER_MAX_WAIT` (default 30m) bounds the wait: past it, a daemon busy only with background shells exits, and one with running tasks gives the handover up. The notification stream sends `daemon.handover` (`state` `exiting` or `abandoned`), and the TUI rebinds to the next daemon on its own.
- **Earlier messages load on scroll** (PRD-049, P157): a resumed conversation loads its earlier messages 200 at a time as you scroll near the top, instead of fetching the whole transcript after the first frame; `ctrl+f` loads the rest before it searches.
- **Completion of models and MCP servers** (PRD-053, P157): `--model` completes the models the settings name, `--provider` the configured providers, `mcp get|remove|approve|deny|login|logout` the configured MCP servers, and `goal-max` commands the run ids of a running daemon; `install.sh` prints the line that turns completion on for your shell.

### Fixed

- `daemonAutoUpgrade` in a settings file had no effect: it was not merged, so the default `idle` always applied (P157).

## [0.8.139] - 2026-12-22

### Changed

- **Stale daemon handover** (PRD-052, P156): a client from another build replaces the per-user daemon when nothing runs in it, or asks it to exit once idle (`POST /v1/runtime/handover`) with a notice; the lock and `/v1/runtime/info` carry `build_id`, and info adds `running_tasks` and `background_shells`; settings `daemonAutoUpgrade`.
- **Shell completion and suggestions** (PRD-053, P156): `onlybash completion bash|zsh|fish|powershell`, a hidden `__complete`, `did you mean` for mistyped commands and subcommands, and a check before sending a short prompt that looks like a mistyped command.
- **Fast resume** (PRD-049, P156): `GET …/transcript` sends the stored file with an ETag and takes `?tail=` and `?offset=&limit=`; resuming draws the newest 200 entries first and loads the rest after the first frame; agent transcripts render once per width.
- **File mention index** (PRD-050, P156): `@` offers every non-ignored file and folder of the workspace (git's list, or a `.gitignore`-aware walk; up to `ONLYBASH_MENTION_MAX_FILES`), ranked by fuzzy match.
- **Prompt history search and editor** (PRD-051, P156): `ctrl+r` reverse-searches what you typed (tab: all projects); `ctrl+g` edits the prompt in `$EDITOR`; history loads from the end of the file (52 MB: 1.14 s → 55 ms) and is compacted past `ONLYBASH_HISTORY_MAX_BYTES`.
- **Shell output capture** (PRD-046, P156): the live shell log is a ring buffer (10 MiB of output: 9.1 s and 5.46 GB → 4.0 ms and 2.09 MB); bash results keep the beginning and the end of long output, and output that outgrew the result is kept whole in `tool-output/<shell>.log`, named by `output_path` and readable with `read`.
- **Parallel read-only tool calls** (PRD-047, P156): adjacent calls that only read and need no approval (`read`, `web_fetch`, `web_search`, read-only `bash`) run together, up to `ONLYBASH_TOOL_CONCURRENCY`; other calls are barriers and results stay in call order.
- **Live command output** (PRD-048, P156): `tool.output` events carry a running command's newest lines, drawn under its row in the TUI; `GET /v1/shells/{id}?offset=` returns only new output and the Background page follows shells by offset.

## [0.8.138] - 2026-12-22

### Added

- **PRDs 043–053** (P155): a study of v0.8.137 and ten planning documents for a faster, friendlier OnlyBash — cache-stable system prompt, rate-limit-aware retries, shell output capture, parallel read-only tools, live command output, fast resume, a file mention index, prompt history search and `$EDITOR`, stale-daemon handover, and shell completion (`docs/prds/README.md`).
- **Transcript search** (PRD-034, P154): `ctrl+f` finds text in the conversation incrementally, with a match counter, `n`/`N` jumps, `esc` restoring the old scroll and viewport-only highlighting; `/search <text>` and a remappable `search` action open the same.

### Changed


- **Cache-stable system prompt** (PRD-044, P156): the permission mode, todo list and remaining budget moved out of the system prompt into a `<system-reminder>` turn context on the newest message, sent when it changes and repeated on the message that carried it, so every request's prefix is read back from the provider's prompt cache; `/usage` shows the share of prompt tokens read from cache.
- **Rate-limit-aware retries** (PRD-045, P156): refused model requests (429, 408, 5xx, 529) and failed connections are retried up to 10 times with 1–32 s jittered backoff honouring `Retry-After` and rate-limit reset headers, bounded by `ONLYBASH_MAX_RETRY_WAIT_MS`; each wait emits `model.retry`, shown as a countdown in the TUI and on `onlybash run`'s stderr.

- **Resumable task event streams** (PRD-028, P154): the SSE stream accepts `after_seq`/`Last-Event-ID`, sends `id:` per frame, and the TUI, `run`, print mode and `task watch` reconnect from the last sequence instead of ending the turn; the server waits without a goroutine per wait.
- **Batched event persistence** (PRD-030, P154): one store write per batch, one writer per task with contiguous unique sequences, the real sequence in notifications, and a unique `(task_id, seq)` index with a de-duplication migration.
- **Coalesced transcript saves** (PRD-031, P154): `SaveAsync` records a version and the writer encodes at most once more per burst; no-op saves are skipped and `Save` stays the durability barrier.
- **Strict list queries, complete filters and keyset cursors** (PRD-032, P154): invalid query values are 400s naming the parameter, filters run in the store before `limit`, the documented `label`/`auto` agent filters are wired, `slim` is a defined projection, and lists return `next_cursor`.
- **Hub refresh without full scans** (PRD-033, P154): the hub refreshes only while visible, one fetch at a time, asks for one row per session plus the project filter, fetches both lists concurrently and shares the agent-name cache.
- **Agent record lifecycle** (PRD-035, P154): auto-created agents are labelled, CLI agents are reused, purged sessions release their agents, a retention-bounded reaper removes unreferenced ones, and listings hide auto agents by default.


## [0.8.137] - 2026-12-21

### Changed

- **PGO was evaluated and dropped** (PRD-038, P152). A merged benchmark profile was A/B'd with benchstat over 10 runs: the TUI geomean was 10.70 % slower and the store geomean 14.06 % slower (`ScrolledUpdate` +15.15 %, `ListEvents` +27.98 %), while the binary grew by 147,456 B. The gate needs a ≥ 5 % geomean improvement with no benchmark worse by > 3 %, so no `default.pgo` is committed and no runtime code changed; `scripts/pgo-profile.sh` and `evidence/168-pgo-gate.txt` keep the decision reproducible.


## [0.8.136] - 2026-12-21

### Changed

- **Hot paths: provider stream decoding, transcript rendering, store autosaves and SSE delivery** (PRDs 039-042, P152). Shared SSE line reader and builder text across the Anthropic/OpenAI/Codex readers (2.9x faster parse, 5.7x fewer allocs); transcript flat-list splicing, a cached joined body and no full-window copy while scrolled (~3x faster, -78 % bytes); struct encode keys, a reused buffer and swapped cache maps in store saves (-32 % time, -93 % bytes, 33 allocs from 10,130); one buffered SSE writer with a reused JSON encoder (wire bytes unchanged).


## [0.8.135] - 2026-12-21

### Changed

- **The Postgres store uses `database/sql` with `lib/pq`** (PRD-037, P152). pgx and its transitive modules leave the build: the stripped binary drops 19,550,368 B → 16,257,184 B (-3,293,184 B, -16.8 %), 332 → 309 packages and 59 → 54 modules. Every Postgres behaviour is kept - same DSNs, schema, SQL, transactions, pooling, CAS, idempotency and unique-violation mapping - and the full Postgres suite runs against a real server under `-race`.


## [0.8.134] - 2026-12-21

### Changed

- **One canonical, reproducible release build with a binary-size budget** (PRD-036, P152). `make build`/`install` and goreleaser now share `CGO_ENABLED=0 -trimpath -ldflags "-s -w -X …"` with deterministic version, commit and commit-date values: the local artifact drops from 27,801,267 B to 19,550,368 B and two builds are byte-identical. `scripts/binary-size.sh` reports the size, sections and per-module attribution, checks reproducibility and enforces a 19,700,000 B linux/amd64 budget in CI; feature-inventory goldens pin the API routes, tool names, CLI commands, providers and settings keys.


### Changed

- **`/model` names the current model in its menu description** (P150), as Claude Code's "Switch model (currently …)" does. The slash menu and the help sheet append `(currently <model>)` for the conversation on screen, including a viewed agent's model.


## [0.8.133] - 2026-12-21

### Changed

- **Per-session event logs with bounded stream-frame retention** (PRD-029, P148). The per-user daemon keeps each session's events in its own append-only JSONL file under `~/.onlybash/sessions/<id>/events.jsonl`, as Claude Code keeps one transcript per session; stream frames are kept only as a 64 KiB tail per task, record events are kept, and a cursor below the window gets one `events.gap`. `state.json` no longer stores events: existing ones migrate into the session logs on first open, de-duplicated by id, and `PurgeSession` removes the log.


## [0.8.132] - 2026-12-21

### Changed

- **goal-flow rows start flush left with a `■` connector** (P141, P142). The connector rows in the `/goal-flow` transcript (clarification recorded, goals decided, implemented, plan updates, control requests and command replies) use `■` and line up with the phase's `◆` header instead of being indented two spaces; wrapped lines align after the connector. `docs/tui.md` and PRD-025 follow.
- **`/goal-flow` is renamed `/goal-max`** (P143). The TUI command, its hints, prompts, transcript labels, status line and the Goals sheet use the new name. The internal workflow name `goal_flow`, the `goal.*` events and the `[goal-flow phase: …]` prompt markers are unchanged, so existing runs and the API keep working. Docs updated.

## [0.8.131] - 2026-12-21

### Fixed

- Permission modes can be changed during an active goal-flow: Shift+Tab now works with the Goals sheet and phase question dialogs open, and a mode chosen mid-run applies at the running phase's next tool call, including the read-only clarify, goal-decision and summary phases. A mode selected before the run starts still respects those phase ceilings, managed settings restrictions remain enforced, and a new run starts without the previous run's override.

## [0.8.130] - 2026-12-21

### Changed

- Removed the redundant `Todos (completed/total)` label from the live checklist; task rows and status glyphs remain.

- ChatGPT account sign-in is now advertised as `onlybash auth login codex`; the legacy `chatgpt` alias and existing stored credentials remain compatible.

### Fixed

- Permission-mode changes during goal-flow persist across phase turns instead of being overwritten by inherited task settings. Workflow startup applies the selected session mode and reports failed permission updates. Read-only phase mode ceilings remain enforced.

- Streamed OpenAI-compatible (`chat/completions`) responses now decode the same cache-usage shapes as whole-body responses (OpenAI `prompt_tokens_details.cached_tokens`, DeepSeek `prompt_cache_hit_tokens`, `input_tokens_details.cached_tokens`, gateway `cache_read_input_tokens` and cache-write fields), so cache-read/write reporting does not depend on streaming. Regression tests cover streamed usage shapes and that streamed requests keep the cache key, retention and gateway breakpoints with `stream_options.include_usage`.

## [0.8.129] - 2026-12-20

### Changed

- **No implicit execution caps for goal-flow phases or new CLI agents** (P134).
  - Goal-flow phases no longer impose fixed per-phase turn caps (clarify 10, decide_goals 6, implement_goal 25, verify_goal 12, summarize 4). Each phase task inherits the agent's or session's explicit `execution` limits unchanged; an unlimited agent is never cut off by the workflow.
  - `onlybash agent create --max-budget` and `--max-runtime` now default to `0` (unlimited) instead of `$5` and `3600` seconds; `onlybash agent get` prints `0` as `unlimited`.
  - Explicit limits remain opt-in (`execution.max_turns`/`max_tokens`/`max_budget`/`max_runtime`, `--max-turns`, `--max-budget-usd`, `ONLYBASH_MAX_TURNS`, `maxOutputTokens`, `autoCompactTokens`), and safety/resource bounds are unchanged (64 KiB per-tool result cap, command/background-shell timeouts, memory and compaction caps, 4-level delegation depth, MCP timeouts and output caps).
  - Documented the complete limits inventory in `docs/configuration.md` and reconciled stale lifecycle, architecture, API, CLI, operations, PRD and guide references.

## [0.8.128] - 2026-12-20

### Added

- **Extended prompt caching and wider cache-hit accounting across providers** (P133).
  - OpenAI/Azure chat-completions and the ChatGPT Responses API send `prompt_cache_retention: "24h"` when `promptCacheTTL` is `"1h"` or the new `"24h"`; `"24h"` is also accepted in settings (`24h` maps to Anthropic's 1-hour maximum there).
  - Cache hits are read from OpenAI (`prompt_tokens_details.cached_tokens`), DeepSeek (`prompt_cache_hit_tokens`), the Responses API (`input_tokens_details.cached_tokens`), gateways (`cache_read_input_tokens`, `cache_creation_input_tokens`, `cache_write_input_tokens`) and Anthropic; cached tokens are not billed twice.
  - The runtime meter accumulates `cache_write_tokens` and bills them at the model's `cacheWrite` price.

## [0.8.127] - 2026-12-20

### Fixed

- Runtime error feedback no longer loses buffered stream errors or labels an unconfirmed disconnect as successful completion. Partial answers stay above failures, empty failures have a diagnostic, and nested ChatGPT stream errors retain their reason. Quota exhaustion now explains checking limits, waiting for reset, or switching with `/model` rather than suggesting an immediate retry.

## [0.8.125] - 2026-12-20

### Removed

- **The website moved to its own repository**, `onlybash-website`, with its history (P129). `website/`, `netlify.toml` and the "Website links" CI job are gone from this repository; the site still reads the provider registry from this repository's main branch.

## [0.8.124] - 2026-12-20

### Changed

- **The website is redesigned** in a light gallery style: fog-white ground, one blue action, the system typeface, pill buttons and a centred hero (P124). The landing page leads with "free and open source", a one-line install, the full tool list, 21 providers with their real logos and the daemon's clients, and it loads no Tailwind or client router. Sections are as tall as their content (P127). Inner pages share the palette, header and footer; dark mode, glass surfaces and GSAP motion are gone.
- **Copy buttons show a clipboard icon** instead of the word "Copy" (P125), and the guide pager is two plain previous and next links (P126).

## [0.8.123] - 2026-12-20

### Changed

- **User messages sit on a dark background band** in the transcript, as in Claude Code (P122). The band is padded to a rectangle across wrapped lines and follows the theme: grey 236 in dark themes, 254 in light ones. Plain output is unchanged.

## [0.8.122] - 2026-12-20

### Added

- **goal-flow wave 3: usable by people** (PRDs 024 and 025, P121). The `ONLYBASH_EXPERIMENTAL_GOAL_FLOW` gate is gone.
  - **API and events.** `GET /v1/workflows`, `POST`/`GET /v1/sessions/{id}/workflows`, `GET /v1/workflow-runs/{id}` and its long-polled `/events`, `pause`/`resume`/`cancel`, and goal routes (`GET`/`POST …/goals`, `PATCH …/goals/{goal_id}`, `POST …/goals/{goal_id}/{move|postpone|skip|delete|bring_forward}`) with `If-Match` revisions. `workflow.*` and `goal.*` events; a Go client; `{"op":"workflow"}` on the session control socket.
  - **TUI.** `/goal-flow <intent>` and `status`, `goals`, `pause`, `resume`, `cancel`, `add`, `edit`, `move`, `skip`, `postpone`, `delete`, `first`; transcript rows per phase; a status line above the prompt; the Goals tab; esc pauses; the hub row and `onlybash attach` follow the run.

### Fixed

- Found by the wave 3 live run (gpt-6-luna, `evidence/goal-flow-wave3/`):
  - Tool schemas with no required fields sent `"required": null`, which the gateway refused for `list_goals`; it is now `[]`.
  - After a daemon restart, `/goal-flow resume` answered "not found": a clean stop now releases its claim on paused and failed runs, and a running daemon takes over runs whose owner's lease lapsed.
  - `/goal-flow add rate limiting to the API` with no run was read as the `add` subcommand; it now starts a run with that intent.
  - A terminal following behind fast phases printed a phase's rows before that phase's turn; rows now wait for their turn.
  - A person's goal change during a phase now reaches the running phase turn at its next tool call.
  - The completion row counted phase turns from a stale local record; the Goals tab cut notes off; long failure reasons are wrapped instead of truncated.

## [0.8.121] - 2026-12-20

### Added

- **goal-flow wave 2: safe to leave running** (PRDs 022, 021 and 023, P121). Still experimental behind `ONLYBASH_EXPERIMENTAL_GOAL_FLOW=1`.
  - **Durable runs.** Workflow runs are stored with every backend (memory, the daemon's state file, and the new Postgres `workflow_runs` table, which has a partial unique index for one active run per session). Each write is a compare-and-swap on the run's version.
    - Phase entry is saved before its task is submitted.
    - A transition tool saves its data and the next phase together, and a failed save rolls both back.
    - A run is claimed by one daemon at a time (`owner`, a 30 s lease renewed every 10 s). A daemon that loses the claim stops writing, and its goal mutations answer `goal_owner_conflict`.
    - A clean daemon stop pauses runs (`daemon_stopped`) and the next start resumes them. After a crash, runs with an expired lease are taken over, and their interrupted phase counts as an attempt.
    - A context that fails to decode marks the run failed and is never repaired.
  - **Phase controls.** `postpone_goal`, `skip_goal`, `bring_forward_goal` and `delete_goal` take an exact `goal_id` and a reason and follow PRD-021's decision table. A control of the active goal is a request: it ends the turn and is applied exactly once at the boundary. Postponed goals run only after every pending goal. The person's `Control` runs the same table.
  - **Attempts and giving up.** Phase tasks that end without a transition are counted as idle (no tool ran) or working (from `tool.end` events, not from the model's account). Each kind gets its own reminder. The idle budget is 5 and the working budget 15. When a budget runs out, the person is asked "Keep trying / Skip this goal / Stop and save the run" (up to three refills). Unanswered within 15 minutes, the run fails in a resumable state. Esc pauses without counting an attempt, a 429 pauses as `rate_limited`, and pausing lets the running phase task finish.

## [0.8.120] - 2026-12-20

### Added

- **goal-flow wave 1: the core loop** (PRDs 018–020, P121), experimental behind `ONLYBASH_EXPERIMENTAL_GOAL_FLOW=1`. There is no command or route yet: waves 2–3 add durability, the API and the TUI.
  - **Turn tools.** The runtime accepts per-run tools from its caller (`runtime.Config.TurnTools`). A successful call to a turn-ending tool completes the run after its round, as `finish` does. Later calls in that round get a "not run" result, and `task.completed` carries `ended_by_tool`. Deny rules and `--tools` never remove a turn tool, and built-in names cannot be taken. `Config.ModeCeiling` narrows a run's permission mode without changing the session's mode.
  - **Workflow driver** (`internal/workflow`). Each phase is an ordinary task on the session, labelled `workflow_run_id`, `workflow_phase` and `workflow_attempt`, and it shares the session's transcript, approvals, budgets and events. A session has at most one active run. Cancelling a phase task pauses the run. A person's prompt sent between phases or while paused carries the phase's tools.
  - **goal_flow** (`internal/workflow/goalflow`). The phases are clarify (plan) → decide_goals (plan) → implement_goal ⇄ verify_goal → summarize (plan). A phase moves only on `complete_clarification`, `finalize_goals`, `goal_implemented`, `verify_goal` or `complete_workflow`; text never moves it. The goal list has stable `gol_` ids, statuses, revisions, bounded receipts and limits, and every mutation goes through one atomic path with rollback. `append_goal`, `insert_goal` and `list_goals` keep the current goal. The person can add, edit and move goals with an If-Match revision. After five phase tasks without a transition, the run fails in a resumable state.
  - `model.Script` is a phase-matching scripted provider for tests. Tests S1–S3 and S14 run in-process (`internal/server/workflow_test.go`).

## [0.8.119] - 2026-12-20

### Added

- **Cluster fabric inbox execution** (sessions wave 4, PRD-014, P120). Servers that share one Postgres and one NATS now act on AMP work requests. Each server consumes its machine inbox and the inboxes of its sessions:
  - `task.submit` starts a turn or queues the message.
  - `task.delegation.request` starts a session, as `spawn_session` does. It needs settings `fabric.acceptSpawn` (user scope only, default off) or `ONLYBASH_FABRIC_ACCEPT_SPAWN=1`.
  - `task.cancel` / `task.delegation.cancel` stop a turn.
  - `session.close` closes the session.
  - `health.ping` is answered.

  Answers (`task.accepted`, `task.delegation.response`, `task.completed` / `task.failed`, at most 64 KiB of output) go to the requester's machine inbox with its `correlation_id`.
  - **Signed envelopes.** The new `auth` field is an HMAC-SHA256 under `ONLYBASH_FABRIC_KEYS` (`key_id=base64` pairs; keys rotate). Unsigned, badly signed or spoofed envelopes are dropped. On NATS the consumers do not start without keys.
  - **Delivery checks.** Every envelope is claimed once (`amp:<key>`, 24 h), so a replay does nothing, and an expired one is answered `task.failed{reason: "expired"}`.
  - **From a run.** `spawn_session(host: "<machine_id>")` uses the fabric when that machine answers on it. The session shows as the mirror `<machine>:<id>`, its finished turns come back as notices, and `send_message` and `session_status` work on it.
  - **API.** `POST /v1/fabric/messages` signs for the authenticated caller (`source.principal`). `GET /v1/fabric/sessions` shows `consuming`.
  - Evidence: `evidence/sessions-wave4/` (two servers on NATS with JetStream and Postgres, gpt-6-luna).

### Fixed

- The fabric registry no longer lists mirrors of sessions on other hosts as live endpoints (`GET /v1/fabric/sessions` showed them).

## [0.8.118] - 2026-12-20

- **Sessions wave 3 closed (P119).** The two fixes found in the wave 3 live run were re-run live against a real SSH-only host. The "too old" message now names onlybash and the remedy, and the shared SSH master ends with the tunnel, on idle close and on `onlybash stop`. The progress tracker in `docs/prds/README.md` now marks waves 2–3 and PRDs 011–013 as released (🚀), and 016 lists S11 and wave 3. Evidence `evidence/remote-sessions-wave3/05-live-rerun-of-fixes.txt`. Docs only; no code changed.

## [0.8.117] - 2026-12-19

### Added

- **Remote hosts over SSH** (wave 3, PRD-013).
  - `remoteHosts.<name>.ssh` (`onlybash remote add gpu --ssh me@gpu`) is
    enough to use a machine you reach only by SSH. Your SSH setup applies.
  - On first use the daemon checks onlybash there, installing it pinned to
    this version only with `install: true`. It then starts the remote
    daemon (`onlybash daemon ensure`), reads its control key over the SSH
    channel (memory only), and forwards its loopback API to
    `~/.onlybash/ssh/<name>.sock`.
  - Nothing listens on the host but its loopback, and no token is typed.
  - The tunnel re-establishes after a drop and closes after
    `ONLYBASH_REMOTE_IDLE_MS` (15 min) with no mirrored session.
  - `onlybash remote test` prints each bootstrap step.
  - New settings `sshOptions` (`ProxyCommand` and the like refused),
    `install` and `binary`. New commands `onlybash version --json` and
    `onlybash daemon ensure|key`.

### Documentation

- Remote hosts: how to run the host server, and that an agent's shell could
  add a host (guide answer "Can the model start remote sessions by itself?").

### Fixed

- A data race in the SSH-host tests: the ssh binary path is now read
  atomically, and the S11 test keeps its stub until both servers close.

## [0.8.116] - 2026-12-19

### Added

- **Sessions on other machines** (wave 2: PRD-011, PRD-012, PRD-015 remote).
  - `spawn_session {host, workspace}` starts a session on another OnlyBash
    server named in user settings `remoteHosts`. The workspace is a folder
    there, a git URL it clones, or this project as a git bundle
    (`from_local`, `include_uncommitted`).
  - The daemon keeps a mirror `<host>:<id>` and follows the host's change
    stream. It gives the spawner one notice per finished turn, including
    after a disconnect.
  - `send_message`, `session_status` and `onlybash attach|logs|stop|rm
    <host>:<name>` reach the host through the new proxy
    `/v1/remote/hosts/{host}/…`, which adds the host's token. `rm --on-host`
    deletes the session there too.
  - The hub shows an `@host` badge and `⚠ unreachable: <reason>`; Enter
    names the attach command. The footer reads `← n agents · k on host`.
    On the host, rows read `↳ from <machine>`.
  - Approvals of a host's session can be answered through the proxy.
  - New command `onlybash remote list|test|login|add`.
  - New API routes `GET /v1/remote/hosts`, `POST /v1/remote/spawn` and
    `POST /v1/remote/bundles`. `runtime/info` now reports `api_version`,
    `machine_id` and `capabilities`, and `events/stream?session_id=a,b`
    follows several sessions.
  - New settings `remoteHosts` (user/managed only) and `acceptRemoteSpawn`,
    and env `ONLYBASH_REFUSE_REMOTE_SPAWN`.
- **`/status` shows the control socket**: a `Control socket` row with the
  session's `uds:` address, or why it has none. `GET /v1/sessions/{id}`
  returns `control_socket` / `control_socket_error`.

## [0.8.115] - 2026-12-19

- **Agents can start other sessions (P116, wave 1 of PRDs 009/010/015).** On the per-user daemon a run gets `spawn_session {prompt, name?, project_dir?, model?, effort?, permission_mode?, isolation?, notify?}`. It starts a background top-level session with its own agent, as `onlybash --bg` does, in an existing folder (optionally in its own git worktree). Repeating the same tool call is idempotent. The new session has no parent task, so it is its own conversation. Lineage is recorded as `spawned_by` on the session (`GET /v1/sessions?spawned_by=`) and in the task metadata. When one of its turns ends, the spawner is told before its next model call (`notifySpawner: "turn"` starts a turn instead), and the events `session.spawned` and `session.notice_delivered` are recorded. `session_status {session_id, action: status|output|stop|list}` follows only the sessions its own conversation spawned. In the TUI, the rows read `● Session(demo · ./demo)` and `● SessionStatus(list)`, a finished turn shows `● Session "demo" finished: completed`, and the hub marks spawned rows `↳ <spawner>`. `onlybash session list` gains `SPAWNED BY` and `--spawned-by`. The tools can be turned off with `spawnSessions: false` or `ONLYBASH_DISABLE_SPAWN_SESSIONS`.
- **Fixed: a flaky sandbox test.** `TestDockerExecReportsUnreachableDaemon` wrote its fake `docker` script from the test process, and another parallel test's fork could inherit the write descriptor, so exec failed with "text file busy". That failure stopped the v0.8.115 tag. A child process now writes the script.
- **PRDs for `/goal-flow` (P113).** `docs/prds/017-goal-flow-study.md` studies agenthicc's hallmark `goal_flow` workflow. Its DAG runs clarify → decide goals → implement and verify each goal (back to implement while verification fails) → summarize. A phase moves only when its tool call succeeds, the model edits the goal list with `append_goal`/`insert_goal`, and postpone/skip/bring-forward/delete wait for a safe point when they hit the active goal. The study also covers checkpoints, attempt budgets and the give-up question. PRDs 018–027 bring this to OnlyBash in four waves: the driver and runtime turn tools, the state machine and transition tools, the goal list and its CRUD, phase controls, persistence and resume, attempts, the API and events, the TUI, the CLI and settings, and verification. No runtime behaviour changed.
- **Session-spawning PRDs in waves (P114).** PRDs 008–016 are now grouped in four waves: local sessions, remote over HTTP, SSH-only hosts and the cluster fabric. Each wave lists its test scenarios and exit criterion.
- **Progress trackers for the PRD waves (P115).** `docs/prds/README.md` tracks each wave and each PRD's implementation (state, branch/PR, tests, evidence, docs, release) for session spawning and `/goal-flow`.

## [0.8.114] - 2026-12-19

- **Every session has a control socket (P112).** The per-user daemon gives each session a Unix domain socket at `$XDG_RUNTIME_DIR/onlybash/<session>.sock` (or `/tmp/onlybash-socks-<uid>/`), so Codex, Claude Code, other OnlyBash sessions and scripts can talk to it directly. Only the same user can connect: 0600 socket, 0700 folder, and a peer-uid check on Linux. The protocol is newline-delimited JSON with `send` (optionally waiting for the answer), `status` and `ping`; a plain text line is also a message. New `onlybash msg <session> "…" [--wait] [--status]` and `onlybash sockets`. `send_message` accepts `to="uds:/path.sock"` and sends its own socket as `reply_to`. The model is told its address (`Control socket: uds:…`), and messages arrive framed as `<cross-session-message from=… from-name=…>`. Docs: `docs/control-socket.md`.
- **Fixed: messages from other agents now show in an open TUI.** With push notifications on, the TUI never checked its inbox, so a `send_message` to an idle session ran unseen. A turn that ended between two checks was missed too. Both now show in the conversation.

## [0.8.113] - 2026-12-19

- **Fixed: a prompt of several lines can be edited across its lines, as in Claude Code (P111).** Backspace stopped at the start of the last line of a multi-line paste, and the lines above could not be reached. Now Backspace and Delete join lines, `Ctrl+J` breaks a line, `←`/`→` cross line ends, and `↑`/`↓` move between lines keeping the column (history on the first line). Measured against Claude Code 2.1.353 with the same keys; test `TestMultilinePromptEditsLikeClaudeCode`.

## [0.8.112] - 2026-12-19

- **PRDs for spawning local and remote sessions from tool calls (P109, P110).** `docs/prds/008`–`016`: a study of v0.8.111 and Claude Code 2.1.353 (gaps G1–G8), then `spawn_session` (local), lineage and completion notices with `session_status`, remote hosts, remote spawning with event mirroring, SSH bootstrap, fabric inbox execution, the client surface, and a verification plan (two-server harness, scenarios S1–S13). Spawned sessions are independent of the sessions that spawned them (their own permission mode, settings, budget and lifecycle). Research notes `research/claude-code-agent-ux/session-spawning-tools.md`, `research/claude-code-cli/2.1.353-help.txt`. Docs only.
- **Ctrl+C clears the prompt, as in Claude Code (P108).** On an idle prompt with text, ctrl+c now clears it (pasted rows included) and saves the text to `↑` history. It also starts the exit countdown, so a second ctrl+c quits. Before, it only started the countdown and left the text. While a turn runs, ctrl+c still stops the turn and keeps the draft, as Claude Code does. The hint now reads `ctrl+c again to exit` (Claude Code 2.1.353 wording). Test `TestCtrlCClearsPromptWithText`.
- **Paste in the input bar matches Claude Code (P107).** Measured live against Claude Code 2.1.353, a bracketed paste now stays in the prompt until Enter. P92's uncommitted change had sent each pasted line as its own prompt; that is replaced. Text with up to 2 line breaks and 800 characters goes in at the cursor, with `❯` on the first row. Anything longer becomes a `[Pasted text #N +K lines]` token, with `paste again to expand` in the footer. Pasting the same text again expands the token. Backspace deletes a token whole and `←`/`→` step over it. Enter sends the full text, and history keeps the token. Evidence `evidence/164-paste-parity.txt`; tests `internal/tui/paste_claude_test.go`.
- **Fixed: `conflict: task is not finished (state RUNNING) (status 409)` after a turn (P106).** The runtime's `task.completed` event was written before the executor saved the `COMPLETED` state, so the TUI asked for the result too early and showed the 409 instead of the answer. The executor now holds that event and writes a single `task.completed` (runtime fields plus executor totals) after the state is saved. The TUI also falls back to the event's `output` if the result is refused, so older daemons don't show the error either. Test `TestTaskCompletedRecordedAfterStateSaved`.

## [0.8.111] - 2026-12-19

- **A turn sent to a subagent or teammate from the agents hub sends the main conversation's session id (P105).** It sent the subagent's own session id (the gap left by P103). The executor now resolves a session to the conversation that spawned it (`conversationID`: the spawning task's session, walked up to a session nobody spawned) for turns, compaction and `/goal` checks. Test `TestHubTurnToSubagentSendsMainID` (fails with the fix reverted).

## [0.8.110] - 2026-12-19

- **Every model request carries the conversation's session id (P103).** `X-OnlyBash-Session-Id`, `X-Session-Id` (OpenCode's) and `X-Claude-Code-Session-Id` (not sent to `api.anthropic.com`), for every provider (Anthropic, OpenAI-compatible, ChatGPT/Codex), on turns, compaction, `/goal` checks and web search. One id per conversation: kept across `--continue`/`--resume`/`attach`, new for a new or forked session; subagents and teammates send the main conversation's id. A header configured in a provider's `headers` under the same name wins. Command Code's Provider API refuses requests without a session id from 2026-12-23. Tests `TestSessionHeadersPerHost`, `TestWithSessionIDKeepsOuterID`, `TestSessionHeadersOnTheWire`, `TestRunCarriesSessionID`, `TestExecutorSendsSessionID`, `TestRunsInsideAConversationSendItsID`.

## [0.8.109] - 2026-12-18

- **`onlybash -c` attaches to a background session instead of killing it (P96).** `-c` / `--resume` on a background session now opens it attached, as `onlybash attach` does: ctrl+z, or ctrl+c twice (`Press Ctrl-C again to detach (the session keeps running) · esc to interrupt`), returns to the shell and leaves the turn running in the daemon; Esc still stops it. `/background` (`/bg`) now acts at once during a turn instead of waiting in the queue. Tests `TestAttachedCtrlCDetachesWithoutCancelling`, `TestCtrlCStillInterruptsOwnTurn`, `TestBackgroundIsImmediateDuringTurn`; live `evidence/159`.
- **An attached session keeps its permission mode (P97).** `GET /v1/sessions/{id}` reports `permission_mode` (the live mode, else the latest top-level turn's). `attach`, `-c` and `--resume` adopt it unless `--permission-mode`/`--dangerously-skip-permissions` is given, and a session opened from the agents hub shows and keeps its own mode (shift+tab changes that session's mode; the main conversation's returns on leaving). `bypass permissions` no longer turns into `auto` after a detach and reattach. Tests `TestGetSessionReportsPermissionMode`, `TestViewedSessionKeepsItsPermissionMode`; live `evidence/159`.
- **Enter on the slash menu fills `/<command> ` instead of running it (P98).** `/expo` Enter → `/export ` with its argument hint; a second Enter runs it. Test `TestSlashMenuEnterFillsCommandAndSpace`; live `evidence/160`.
- **Broken model response streams are retried (P99).** `anthropic: api_error: WebSocket stream error: IO error: Connection reset by peer (os error 104)` failed the turn: only failures before the response were retried. A stream that breaks mid-way (an upstream `api_error` or `overloaded_error` event, a connection reset while reading, an early end) is now sent again with backoff (0.5s→8s, default 5 attempts, `ONLYBASH_MAX_RETRIES`), for Anthropic and ChatGPT/Codex; request errors are not retried and an exhausted `overloaded_error` is still a rate limit. Tests `TestAnthropicRetriesWebSocketStreamError`, `TestAnthropicRetriesConnectionClosedMidStream`, `TestAnthropicStreamRetriesAreBounded`, `TestAnthropicRequestErrorEventNotRetried`, `TestAnthropicOverloadedRetriedThenRateLimited`, `TestTransientStreamMessage`.
- **The agents hub no longer opens by itself when a turn ends (P100).** A regression from PRD-002: push notifications, the agent poll and the reconciliation tick refreshed the hub with `loadHub(false)`, which opens it, so about a second after every turn the conversation was replaced by `Your session moved to the background · enter/→ to open …`. Background refreshes use `loadHub(true)` again (an open hub still updates). Test `TestBackgroundRefreshesNeverOpenTheHub` (mutation-checked); live `evidence/161`.
- **True token streaming (PRD-005).** Model text now reaches the TUI as it is generated instead of after the call returns. Providers gain `CompleteStream(ctx, req, StreamHandler{Text, Restart})`: Anthropic and ChatGPT/Codex pass each text delta on; OpenAI-compatible chat completions request `stream: true` (+ `stream_options.include_usage`) only when streaming and assemble tool calls per index, falling back to the whole-body path when a gateway answers with JSON or refuses the stream (400). The runtime batches deltas into `model.delta` events (≤ one per 96 bytes or 30 ms; a 480-byte answer streamed in 69 chunks becomes ≤ 7 events) and reconciles them with the final text; a stream retried after text was shown emits the new `model.restart`, which the TUI and `--print` clients use to drop that text. Tests `TestAnthropicCompleteStreamPassesTextDeltas`, `TestAnthropicRetryAfterTextRestartsTheStream`, `TestOpenAICompleteStreamDeltasAndToolCalls`, `TestOpenAICompleteDoesNotStream`, `TestOpenAIStreamFallbacks`, `TestCodexStreamPassesTextDeltas`, `TestStreamedDeltasArriveBeforeTheCallReturns`, `TestNonStreamingProviderStillEmitsDeltas`, `TestStreamRestartWithdrawsText`, `TestModelRestartDropsStreamedText`; live `evidence/162`.
- **UI responsiveness: off-main workspace scans, cached styles, a leaner model and one-step key bursts (PRD-006).** The @mention workspace walk (`workspaceFiles`, up to 200 files) and repository scan now run in `loadMentionSources`' command goroutine; `Update` on `agentsLoadedMsg` only assigns the slices (a scan that predates an `/add-dir` keeps the repositories `/add-dir` refreshed). Style sets are built once per (plain, theme) and shared (`newStyles`/`stylesFor` return a cached `*styles`), so renderers no longer construct lipgloss styles per block: `RenderTool` (styled) 20 → 13 allocs, `RenderAssistant` 24 → 17, idle styled `View` 133 → 112 allocs. `RenderHeader` uses the working directory captured when the model is built instead of `os.Getwd` per frame (21 → 17 allocs). The value-copied `model` shrank from 12,664 to 7,712 bytes (`unsafe.Sizeof`). A multi-rune key burst that can only be typed text is inserted in one `Update` instead of one recursive `Update` per rune: a 20-rune burst went from 555 allocs / 1.10 MB to 46 allocs / 17 KB per burst (~16–30 ms → ~0.23–0.40 ms on a loaded host); bursts that start shell mode or help on an empty prompt, hit a rebound key or arrive while a sheet, panel or menu is open still go rune by rune, so typed "end"/"up"/"enter" stay text. The agent view takes one separator pass (its spaced replay history is joined with the spaced tail by `spaceJoin`) instead of re-running `spaceBlocks` over the whole view per frame. Removed the unused `refreshAgents`/`agentsRefreshedMsg`. No visual change.
- **Push event delivery and adaptive polling (PRD-002).** `GET /v1/tasks/{id}/events/stream` now pushes events from store change notifications (`store.EventNotifier`, implemented by the in-memory store) instead of scanning every 250 ms; legacy stores keep the poll fallback. New `GET /v1/events/stream` SSE delivers lightweight `task.changed` / `session.changed` notices (optional `session_id`/`agent_id` filters). The TUI subscribes once, debounces notices, and on the push path replaces its 1.2 s agent poll and 2 s inbox poll with a 15 s reconciliation poll and a 30 s inbox check; servers without the endpoint keep the old loops. Tests `TestStreamEventsPush`, `TestStreamWaitsWithoutPolling`, `TestNotificationsStream`, `TestTUIHandlesNotificationsDebounced`, `TestTUIStopsFastPollingWhenIdleAndFallback`.
- **Incremental cached transcript rendering (PRD-001).** `View()` at 1,000 blocks dropped from ~78 ms/row-rebuild and 30k allocs to ~0.15 ms and ~57 allocs in steady state (styled: ~0.52 ms), and scrolled `Update+View` from ~98 ms to ~0.24 ms. Static history blocks keep their spaced line layout cached per entry; only marker blocks (header, tool groups, agent rows, folded errors) re-expand. `bodyView`/`bodyLines` slice the cached flat lines instead of re-joining and re-splitting the transcript, with a legacy fallback for unterminated-block layouts. Tests `TestRenderCacheMatchesLegacy`, `TestConversationLinesWithQueueAndTail`.
- **Benchmarks and performance budgets (PRD-007).** Committed benchmarks for the TUI (`BenchmarkView50/200/1000[Styled]`, `BenchmarkScrolledUpdate`, `BenchmarkKeyRune`), store (`BenchmarkListEvents`, `BenchmarkAppendEvent`, `BenchmarkListTasks`, `BenchmarkMemorySave`), transcript (`BenchmarkTranscriptSize/Save/Prune/Messages`, `BenchmarkContextBreakdown`), SSE parsing (`BenchmarkAnthropicStreamParse`) and SSE delivery (`BenchmarkStreamDelivery`). `TestPerformanceBudgetView`, `…Store`, `…Transcript` and `…StreamLatency` run in `go test ./...` (skipped under `-short`, time bounds ×10 under `-race`) and fail on order-of-magnitude regressions: disabling PRD-001's render cache (55k allocs/op) or PRD-004's cached size (4.4 ms/op) fails them. CI gains a one-iteration benchmark smoke step. Measured after PRD-001–006 (`evidence/163`): View at 1,000 blocks 160–220 ms → ~0.1 ms (120k → 58 allocs); `Transcript.Size` 97–170 ms → ~60 ns. Docs: `docs/OPERATIONS.md` "Performance budgets", `CONTRIBUTING.md` "Performance".
- **Docker executor reports an unreachable daemon (P101).** When the docker CLI could not reach its daemon (`permission denied while trying to connect to the docker API…`, `Cannot connect to the Docker daemon…`), `Exec` returned an ordinary "exit 1" with that text in stderr, so the agent took an infrastructure failure for its own command failing. It now returns an error wrapping the new `sandbox.ErrUnavailable`; a real failure inside the container keeps its exit code. `TestDockerExecSkipsWhenUnavailable` therefore skips (instead of failing) where the socket is not accessible. Test `TestDockerExecReportsUnreachableDaemon` (fake docker CLI, mutation-checked). Also `TestDelegatorConcurrentChildrenRunInParallel` now asserts that all five children's model calls overlap (peak concurrency) instead of a 1.2 s wall-clock bound that flaked on loaded runners; it runs in ~0.2 s instead of ~0.5–1 s and still fails when calls serialize (mutation-checked).
- **Performance study closed.** `docs/prds/000-performance-study.md` is marked complete: PRD-001…007 are implemented (#99–#106); before/after numbers are in `evidence/158` and `evidence/163`.

## [0.8.108] - 2026-12-17

- **Website guide navigation.** Individual guide pages use compact, content-width navigation cards: `<` for previous and `>` for next, with the next card right-aligned.

## [0.8.107] - 2026-12-17

- **Website terminal showcase: more real screenshots rendered with xterm.js (P92).** The landing hero is now a screenshot gallery of real OnlyBash captures, and `/docs#terminal` adds a live xterm.js replay (12 interactions, 23 frames) with per-scene tabs, frame stepping and playback, plus a screenshot gallery, an `sr-only` full transcript and a poster/no-JS fallback. Frames are curated from the tracked `evidence/*.ansi` captures by `website/scripts/extract-tui-frames.mjs` and sanitised (paths to `/home/dev/…`, session/agent/task IDs to `ses_…`, local ports to `127.0.0.1:PORT`, the 256-colour palette mapped to the neutral 16-colour theme; the script fails the build on any leftover). `website/scripts/make-tui-shots.mjs` renders the same frames through real xterm.js in headless Chromium at 952×584 @2× into `website/public/tui/` (23 PNGs, manifest `website/src/data/tui-shots.json`), and the live replay now uses the same line height (1.6, via shared `XTERM_STAGE`) so the stage matches the screenshots pixel for pixel. Replaces the old single `/terminal.png` hero image. Docs: `website/README.md`, `website/REQUIREMENTS.md`, `/api/markdown/docs` (`## Terminal`), `REQUIREMENTS.md` P92.
- **Store indexes, slim listings and cached autosave (PRD-003).** The in-memory store now keeps per-task event, per-session/parent task, and agent-session indexes, an idempotency-key lookup and a per-record JSON cache for saving: `ListEvents` on 100k events went from ~25.7 ms to ~11 µs, `ListTasks` with session filter from ~1.2 ms to ~212 µs, and a second save after one new event no longer re-encodes 10,000 events. `/v1/tasks/{id}/subagents` and idempotent replay use the indexes; Postgres gains idempotent `parent_task_id`/`idempotency_key` columns and indexes. `GET /v1/tasks` and `GET /v1/sessions` accept `slim=true`, `GET /v1/sessions` accepts `project_dir=` and `count=true`. Tests `TestMemoryIndexesMatchBruteForce`, `TestSlimAndCountListings`.
- **Runtime performance: O(1) transcript size accounting, O(n) pruning, cached context costs and coalesced saves (PRD-004).** `Transcript.Size()` now returns a cached encoded size (1,000 entries: 97–170 ms → ~200 ns) and `Prune` no longer re-marshals the whole transcript per entry. `ModelMessages` avoids deep-copying entries; tool-schema JSON sizes and the todo/git facts in the system prompt are cached per run instead of re-marshalled/re-read each turn; transcript saves after tool batches coalesce in a background writer, drained synchronously at completion cues (prompt start, finish, completion). Tests `TestTranscriptSizeMatchesMarshal`, `TestTranscriptConcurrentAppendSize`, `TestTranscriptSaveAsyncCoalescesAndDrains`; benchmark baseline in `docs/prds/000-performance-study.md`.

## [0.8.106] - 2026-12-16

- **Performance study and PRDs for a faster TUI (P91).** Added `docs/prds/000-performance-study.md` (architecture, code-quality and performance findings with baseline measurements in `evidence/158-performance-probe-baseline.txt`) and PRDs 001–007 covering incremental/cached transcript rendering, push events with adaptive polling, indexed store and incremental autosave, transcript byte accounting and bounded persistence, true token streaming, off-main-thread UI work with cached styles, and benchmark/regression gates. No runtime behaviour changed yet.

## [0.8.105] - 2026-12-16

- **Website: removed “What each tool does” and the “Keep it simple.” slogan.** The landing-page tool list no longer links to `/docs#tools`, and the hero, `website/README.md` and badge no longer carry the slogan (P90).

## [0.8.104] - 2026-12-16

- **`/<command> @<mention>` opens the mention picker, and files, repositories and MCP servers can be matched (P89).** Typing `@` after a slash command (`/goal @repo`, `/compact @main.go`) — or anywhere in a sentence — opens the picker; `Enter` or `Tab` inserts `@token `. Alongside agents and workspace files, the picker now lists git repositories (the workspace's own repository, repositories nested in the workspace, and each `--add-dir` working directory's repository, with same-named repositories disambiguated as `@parent/name`) and the configured MCP servers with their live state and tool count. Tests `TestMentionTargetsIncludeRepositoriesAndMCPServers`, `TestCommandThenMentionOpensPicker`, `TestWorkspaceRepos`; live probe of Claude Code 2.1.347 (`/compact @`, `/goal @`) in `evidence/157-command-mention-picker.txt`.

## [0.8.103] - 2026-12-15

- **Slash commands complete mid-prompt and commands show argument hints (P88).** As Claude Code: a `/` that opens a word anywhere in the prompt completes the command under the caret — `/goal /st` offers `/status` and `Tab` makes it `/goal /status`, `hi /st` becomes `hi /status` leaving `hi ` alone — while a slash inside a path or URL (`src/agt/tui`) opens nothing. Once a command or skill name is complete and a space is typed, its argument hint follows the prompt dim (`/goal  [<condition> | clear]`, a skill's `argument-hint: "[env]"` → `/deploy  [env]`) and disappears when an argument is typed. Builtin hints match OnlyBash's real arguments. Tests `TestSlashTokenFindsCommandAnywhere`, `TestGoalNestedCommandPickup`, `TestMidPromptSlashCompletionKeepsPrompt`, `TestArgumentHintForBuiltin`, `TestArgumentHintForSkill`, `TestMenuAcceptKeepsArgumentCommandsOpen`, `TestSkillWithoutHintStillRunsOnEnter`.
- **Fixed: ctrl+x ctrl+s ("send now") no longer cancels the running tool or turn (P87).** Pressing ctrl+x ctrl+s while a turn ran called `POST /v1/tasks/{id}/cancel`, so a running `Bash(...)` was killed and reported `command interrupted: context canceled`, the transcript showed `■ cancelled`, and the queued prompt went out as a separate new turn. As Claude Code since 2.1.281, send now now steers: every queued prompt is posted to the running turn's inbox (`POST /v1/sessions/{id}/messages`) and a foreground shell the turn waits on is moved to the background (`POST /v1/tasks/{id}/background`) right after the posts are accepted, so the tool returns "manually backgrounded", the shell keeps running, and the turn reaches its next tool boundary and reads the messages in the same turn. Slash commands and `!` shell lines still wait for the turn to end; a prompt the turn refuses returns to its original place in the queue, and the queued block keeps the order you entered things in. In an agent view, send now moves that agent's running command to the background. Esc and ctrl+c remain the ways to stop a turn. Tests `TestSendNowSteersWithoutCancelling`, `TestSendNowKeepsCommandsQueued`, `TestSendNowBeforeSessionKnown`, `TestSendNowInAgentViewBackgroundsChild`, `TestSendNowToolBoundaryLive` (real server + scripted model).
- **Fixed: `/model` now really switches the model the conversation on screen runs on (P86).** Two defects made it appear not to work. (1) `/model` patched the launch agent, while turns ran on the session's agent's model, and the executor ignored `Session.Model`/`Provider` entirely; a live trace showed `/model` updating `agt_…` and `settings.json` while the viewed session (`AGT Website`) still answered "I'm GPT-6 Luna". The session row is now the source of truth for its turns (`PATCH /v1/sessions/{id}` accepts `model` and `provider`, empty falls back to the agent), and `executeTracked`, `CompactSession`, `CheckGoal` and delegated children read the session's stored choice before the agent's, so a switch survives reattach and restart. (2) When viewing a session from the agents hub, `/model` targeted the launch agent instead of the viewed session. The picker now reads the viewed session's current model from the server, marks and selects it, and writes the switch to that session. **Scope:** Enter saves the pick as the default for new sessions (`provider`/`model` in user settings) and applies it here; `Tab` toggles the scope to this session only and `Ctrl+S` applies session-only at once — a session-only switch never writes settings or touches the launch agent. The result is a short notification above the prompt (`Set model to beta (stub) · this session only`), not a transcript line. `/status` shows the viewed session's model; `onlybash -c`/`attach` show the session's stored model; `/branch` and `/btw` inherit it. **Gate:** `scripts/model-gate.sh` (`make gate`, CI job `Model gate`) runs four end-to-end `TestModelGate*` tests against a real server and a stub model endpoint that records each model requested, covering session-only, default-for-new-sessions, a hub-viewed session, and reattach. Each was mutation-checked (the gate fails when the executor ignores the session model or the picker targets the launch agent). Live `evidence/153-model-session-and-default.txt`.
- **An unready provider is a warning, not a blocker (P86).** `onlybash` exited when the active provider had no key or sign-in ("provider "opencode" is not ready"), although the TUI can pick another provider with `/model` and the daemon serves every configured provider. It now launches with `⚠ provider "opencode" is not ready (no API key or sign-in) — launched anyway; use /model to pick another…` in the conversation and lets the operator continue; a turn still reports the provider's own error if it stays unusable. `TestUnreadyProviderIsAWarningNotABlocker`; live `evidence/154-unready-provider-warning.txt`.
- **Website: design pass following the `impeccable` audit.** Removed gradient text and the headline sheen (the second clause is the same ink in `--headline-muted`); removed kicker labels above headings; replaced the four Unicode guide glyphs with Lucide icons; moved the amber callout onto the monochrome palette; raised small `text-muted/70` and `text-foreground/85` text to solid tokens for 4.5:1 in both themes; made pager dots 24 px targets; the docs pager now uses the shared dot pager; the tools list is a registry list paginated 9 per page; provider cards show the auth kind and key env/host with loading, error and empty states; provider counts derive from the registry (was "Twenty-two" for 21); the license is Apache-2.0 everywhere (footer, terms, Markdown exports, README); `todo_write` is listed; reveals animate transform only so content shows without JavaScript; added a theme-coloured focus ring, selection and scrollbar; the mobile header no longer collides with the nav between 768 and 1024 px; `og:url` and per-page `twitter:title` on every page; contact-form errors are announced with `role="alert"` and `aria-describedby`. `website/REQUIREMENTS.md` records the new design rules.
- **Fixed: stopping a turn (Esc, or ctrl+c while a turn runs) now cancels it on the daemon (P84).** Esc and ctrl+c only closed the terminal's event stream: the screen said `■ Interrupted…` and lost the `esc to interrupt` hint, but the task kept running on the server — still calling tools and spending tokens. Reattaching (`onlybash attach`, `--continue`, the agents hub) showed it still at work, so stopping looked like it had only detached. `model.interrupt()` now also `POST`s `/v1/tasks/{id}/cancel`, which records the cancellation for every terminal; a refused cancel leaves an error line rather than diverging silently. `TestInterruptCancelsOnServer` (mutation-checked). Ctrl+c with queued input also stops the turn now, and ctrl+x ctrl+s stays the explicit "cancel and send the queue" chord.
- **Every session is reachable from the agents hub (P84).** The hub and `onlybash agents --json` built their list only from sessions that had a top-level task in this directory, so a named or background session whose turn ran elsewhere (or that never ran one) was missing and could not be opened. Both now also list background sessions and named sessions (`ctrl+r`, `--name`, `onlybash attach <name>`) that belong to this directory, so any conversation the operator named can be opened from the hub.
- **`/status` names the conversation on screen (P84).** Opened from the agents hub (or `onlybash agents`) while viewing a session, `/status` reported the main conversation's model session id — often the `(starts with the first message)` placeholder — with kind `interactive`. It now shows the viewed session's id, agent, directory and the stored goal (local or another terminal's), with kind `background job · attached`.
- **Fixed: a previous goal's `✔ Goal achieved` / `not met` note no longer carries into a new goal (P84).** Setting `/goal <condition>` on a viewed session cleared nothing, so the old note stayed pinned under the transcript while the new goal ran. A new goal now starts its own notes, and the clear branch records its own command line only.
- **Fixed: mouse-wheel escape fragments leaked into the input box (P83).** Scrolling up and down could fill the composer with text like `;12;20M[<65;9;19M` — SGR mouse reports split across reads (bubbletea treats a short read as an event boundary, so the lone ESC became Escape and the rest was typed as text). The TUI now wraps the terminal input in an escape-sequence reader that hands bubbletea only whole sequences (waiting briefly for the rest of a split CSI/SS3/OSC; a lone ESC still reaches the input promptly). `TestEscapeReaderReassemblesSplitSGR`, `TestEscapeReaderDeliversLoneEsc`, `TestEscapeReaderNeverCutsSequence`, `TestEscapeReaderZeroLengthRead`, `TestCompleteEscapeOSCWithEmbeddedESC`, `TestIncompleteEscapeTail`, `TestEscapeLenOSC`, `TestSafeCut`, `TestCompleteEscape`; live `evidence/150`.
- **The composer wraps a long prompt onto the next line (P82).** Typing past the terminal width used to keep going on the same row and scroll sideways (textinput's viewport). The live input now word-wraps onto as many rows as it needs, continuation rows indented under the text after the prompt glyph, with the cursor on the right row and column; a value that still fits uses textinput's own view as before. `TestWrapInputLongValue`, `TestWrapInputEveryRowFitsWidth`, `TestWrapInputSpaceAtRowEndKept`, `TestTypingLongPromptWrapsInView`, `TestTypingOverWidthWrapsNotClips`, `TestViewHeightBoundedWithLongInput`, `TestViewHeightBoundedWithTodoAndPaste`, `TestCursorLandsOnWrappedRow`; live `evidence/149`.
- **Ask dialog: number keys select an option, and the typing cursor shows on the free-text row (P82).** Pressing 1–N picks that numbered option (as Enter does, and submits); the free-text row's number (`4`/`5`) just moves the cursor there so typing starts, and digits typed there are text. The `█` cursor is drawn on the free-text row even before anything is typed. `TestQuestionNumberKeysSelectOptions`, `TestQuestionFreeTextShowsCursor`, `TestQuestionDigitBeyondNumberedRowsIgnored`; live `evidence/149`.
- **Fixed: a backgrounded session reopened from the in-chat agents hub now opens as its own conversation (P80).** It showed `› From main` at the top and a `◯ main` row in the footer panel, as if it were a subagent of main. Claude Code opens a hub session as its own conversation (no `From main`, no `main` row); OnlyBash's `onlybash agents` already did, but the hub reached with `←` in `onlybash` did not. The hub-opened entry is now marked (`subagentEntry.HubSession`) and gets the same origin line and panel-row rules. A real delegated subagent still reads `› From main`. `TestChatHubSessionOpensAsOwnConversation`, `TestPanelSubagentStillFromMain`.
- **Local executor no longer restricts command paths; bypass permissions lifts the working-directory confinement (P81).** `Local.Exec` no longer scans bash commands for absolute paths outside the workspace — bash can now read and write any host path the daemon can, fixing false "workspace writes were denied" failures. The working directory (`ExecRequest.Dir`) is still confined to the workspace unless `AllowHostFS` is set; the Docker executor still confines the whole filesystem. In `internal/server/executor.go`, bypass permissions (`bypassPermissions`) now forces `AllowHostFS` true for the run (new `sandboxPolicyFor` / `runPermissionMode` in `internal/server/executor_mode.go`), so bypass mode also lifts the directory confinement; auto and manual keep it unless the agent's sandbox sets `allow_host_fs`. This implements the owner's explicit "remove all limits" decision. Tests `TestLocalPathConfinement`, `TestLocalAllowsHostPathsInCommands`, `TestSandboxPolicyForBypassLiftsHostFS`, `TestRunPermissionModeResolution`; docs `IMPLEMENTATION.md`, `ARCHITECTURE.md`.
- **No limits on the main agent by default (P79).** The default execution config capped a run at 2,000,000 tokens, 200 turns, an hour and $5, which killed a long main-conversation turn with `budget exceeded: tokens 2112695/2000000`. `DefaultExecutionConfig` now leaves tokens, cost, turns and wall time unlimited (0); only the per-tool result cap (64 KiB) remains, since it bounds one tool output, not the run. A run without a budget now still loads its memory files (`memoryPromptLimit` falls back to the memory cap rather than 0). Caps are opt-in: `--max-turns`, `--max-budget-usd`, or execution limits in settings.

- **A message to a live subagent now shows the same queued UI as main (P78).** When you type to a still-running subagent, the accepted prompt draws under its conversation with main's exact `❯ …` / `⎿  Queued · ctrl+x ctrl+s to send now` block, and clears when the child reads it at its tool boundary — so the agent view and the foreground view behave identically (the message was already delivered before; only the block was missing). `TestAgentPendingShowsThenClears`, `TestAgentViewBodyShowsPending`, and an assertion in `TestTypingToLiveSubagentPostsToTurn`; live `evidence/147`.
- **Subagents run with no budget of their own; a live subagent takes a mid-turn message, exactly like the main conversation (issue P77).** A delegated subagent previously inherited a halved-and-floored budget, so a long research task died mid-turn with "budget exceeded: tokens …". It now runs `Unlimited` (tokens, cost, turns and wall time all uncapped); the parent's own limits are unchanged, and `childExecution` keeps the parent's mode, tool-output cap and approval policy. The budget line in an unlimited run's system prompt reads "unlimited" instead of a negative remainder that made the model refuse to run commands (`writeBudget`, `Resources.Remaining`). And typing while viewing a still-running subagent now posts the message to that child's running turn (`POST /v1/sessions/{id}/messages`) — read at its next tool boundary as main does — instead of starting a new follow-up task; if the child's turn has already ended it falls back to a follow-up. `TestUnlimitedExecutionNoBudget`, `TestEffectiveExecutionUnlimited`, `TestPromptUnlimitedBudget`, `TestTypingToLiveSubagentPostsToTurn`, `TestTypingToEndingSubagentFallsBack`; live `evidence/146`.
- Fixed: `onlybash mcp add --help` listed `-t stdio|http` but not `sse`, although `-t sse` is accepted. Docs: the MCP section now says there is no restart step after adding or editing a server (each run re-reads the config and connections are keyed by it).
- **MCP: legacy SSE transport and OAuth sign-in (issue #54, P75-roadmap).** Remote MCP servers that still speak the 2024-11-05 HTTP+SSE transport (`"type": "sse"`) now connect: a GET event stream advertising a message endpoint, then POSTs whose responses return on the stream (`TestLegacySSEServer`). Servers that need a user's OAuth (GitHub's hosted MCP, Linear, Sentry, …) are configured with `"auth": "oauth"`: OnlyBash discovers the authorization server (RFC 9728/8414), registers a client, runs the authorization-code grant with PKCE on a loopback redirect, stores the token in `~/.onlybash/mcp-auth.json` (0600, per server) and refreshes it silently, asking for re-sign-in when a refresh is rejected. `onlybash mcp login NAME` (and `--paste` for a headless machine that prints the URL and takes back the redirected address) and `onlybash mcp logout NAME`; `/mcp` shows auth state and offers Sign in / Sign out; tokens are never logged or printed. `TestOAuthFlowExchangesAndStores`, `TestOAuthRefresh`, `TestOAuthServerConnects`, `TestHeadlessLoginPaste`, `TestMCPLogoutAndLoginUsage`.
- **`todo_write`: a task-list tool with live TUI progress (issue #35, P56/P75).** The agent can record and update a checklist (Claude Code's `TodoWrite`: `content`, `status` pending/in_progress/completed, `activeForm`; full list replaced each call, at most one in progress, 1–100 items). State is working memory: saved to the session's `memory/todo.json`, carried into the next turn's system prompt (`## Task list`), never used for task-state recovery. Each call emits `todo.updated`. The TUI draws `Todos (N/M)` with `■`/`▸`/`□` rows above the composer, updating in place (folding past six rows and keeping the in-progress item visible), and the turn summary line ends `· N/M todos`. `TestTodoWriteValidates`, `TestTodoWriteSavesAndEmits`, `TestLoadTodosTolerant`, `TestTodoToolRegistered`, `TestTodosCarryAcrossRuns`, `TestTodoRows`, `TestTodoEventUpdatesModelInPlace`; live `evidence/144`.
- **Long errors fold and expand with ctrl+o, like Claude Code.** A failed turn's message is drawn at column 0 with a red `✗ `, wrapped with a hanging indent, and — past ten rows — cut with `…` on its own row and a dim `  (ctrl+o to expand)`. `ctrl+o` expands the newest folded error in place and folds it again on the next press; it takes precedence over the tool-group and agent ctrl+o targets, which are each cleared when a newer foldable row appears. The provider error body bound rose from 512 B to 8 kB so expansion shows the whole reason instead of a pre-cut one. `TestLongErrorFolds`, `TestCtrlOTogglesFoldedError`, `TestShortErrorNotFolded`; live `evidence/143`.
- Fixed: the `/compact` and auto-compaction rows (`✻ Compacting conversation…`, `✻ Conversation compacted · …`) were indented two spaces like a tool result; they are block openers and now sit at column 0 (`TestCompactionRowsAreNotIndented`).
- Command failures (`/autocompact`, a failed `/compact`) now use the same `✗ ` row as turn failures rather than an indented `  ✗ `.

## [0.8.76] - 2026-12-13

- `/permissions` opens Claude Code's permissions dialog instead of printing a summary: tabs Recently blocked, Allow, Ask, Deny and Workspace; type to search; `Add a new rule…` asks for the rule and where to save it (project local, project for ask/deny, or user settings); Enter on a rule offers to delete it; Workspace adds or removes working directories; Recently blocked lists tool calls a rule or the sandbox refused. Closing writes what changed to the transcript. `/permissions list` keeps the text summary with the mode cycle.
- Fixed: a slash command whose menu had closed (Esc, or a trailing space as in `/permissions `) was sent to the model as a prompt instead of running.
- Deleting a rule from the dialog removes it from its own list only (allow, ask or deny); `/permissions remove` still removes it from all three.

## [0.8.75] - 2026-12-13

- Fixed: `/goal` while a goal was active said "No goal set" in any terminal other than the one that set it (`onlybash agents` → the session, `onlybash attach`, `--resume`). The goal lived only in that terminal's memory. It is now stored on the session (`goal` on `GET /v1/sessions/{id}`; `PUT`/`PATCH`/`DELETE /v1/sessions/{id}/goal`), so every terminal shows `◎ /goal active` and the `/goal` sheet, and `/goal clear` anywhere stops the loop in the terminal driving it at its next check.
- `/goal <condition>` in a session opened from `onlybash agents` sets that session's goal and drives it from there (check at turn end, next `Goal check: …` turn), instead of starting a hidden empty main conversation.
- Fixed: `/goal clear` and `/goal <condition>` typed during a turn waited in the input queue behind the turn; they act at once, as Claude Code.

## [0.8.74] - 2026-12-13

- Fixed (agents hub): a session opened from `onlybash agents` showed two agents in the footer, `◯ main` and the session, and choosing `main` started a new, empty session. The opened session is now the conversation, as with `onlybash attach` and Claude Code: no `main` row, no duplicate row, `› Session <id>` instead of `› From main`, and Esc returns to the hub.

## [0.8.73] - 2026-12-13

- **Consecutive tool calls fold into one row**, as Claude Code's collapsed groups: `● Ran 3 shell commands · 1 failed (ctrl+o to expand)` with the latest call under it, growing in place as calls arrive. `ctrl+o` expands every call with its output and folds them back; when an agent row is newer, `ctrl+o` still views that agent. Text, a prompt or an agent row between calls starts a new row.

## [0.8.72] - 2026-12-13

- `↑` in the input recalls what you typed before in this project, newest first, across sessions (`~/.onlybash/history.jsonl`), as Claude Code; `↓` steps forward and back to the draft. The wheel and PgUp/PgDn scroll the conversation.
- **Queued prompts reach the agent at the next tool boundary**, as in Claude Code, instead of waiting for the turn to end. A prompt typed during a turn is posted to the new `POST /v1/sessions/{id}/messages`. The run reads it after the current tool results and before the next model call, and cannot finish while messages wait. A `user.message` event places it in the conversation. Commands and shell lines still wait for the turn to end.
- Fixed (TUI): words typed in one burst that are also key names (`end`, `up`, `down`, `home`, `enter`, …) were taken as those keys and lost, e.g. `Also end your reply` became `Also  your reply`. Multi-character input is now typed one character at a time.
- TUI durations put a space between units, as Claude Code: `4m 58s`, `1h 2m` (were `4m58s`, `1h02m`).
- `CHANGELOG.md` has one section per release, rebuilt from the tags (each entry under the first release that had it). `scripts/changelog-cut.sh` moves the *Unreleased* entries under the next version before `dev` is merged into `main`, and CI publishes that section as the GitHub release notes.

## [0.8.71] - 2026-12-13

- Fixed (agents hub): with the reply box open (space) or a session being renamed (ctrl+r), the hub's `❯ describe a task for a new session` bar still showed a cursor. Now only the reply or rename field does.

## [0.8.70] - 2026-12-13

- Fixed (agents hub): ctrl+x twice only hid the row in that one hub, and only for finished sessions. Running sessions and background sessions with no task never went, and hidden rows came back in the next hub or after a restart. The second ctrl+x now deletes the session on the daemon with the new `DELETE /v1/sessions/{id}`. That cancels its turns, then removes the session, its tasks, subagents, events, checkpoints, approvals and its folder. The `Store` interface gains `PurgeSession`.

## [0.8.69] - 2026-12-13

- Fixed (TUI): with `↓` on the footer's `N shell(s)` count the input's cursor hides, but nothing showed where focus had gone. The count is now drawn bold in reverse video while focused.
- `⏵⏵ bypass permissions on` is in the shift+tab cycle by default (after plan mode): nothing asks for permission, deny rules still refuse. Before, it needed `--dangerously-skip-permissions` or `--allow-dangerously-skip-permissions`. `permissions.disableBypassPermissionsMode: "disable"` still removes it. `/permissions` lists the cycle on its `Mode:` line.
- Esc on a running turn now leaves `■ Interrupted, what should the Agent do?` instead of `■ interrupted`.

## [0.8.68] - 2026-12-12

- **The agent no longer has `read`, `write` or `edit` tools.** It reads, creates and changes files with `bash` (`cat -n`, `sed -n`, a quoted heredoc, `sed -i`, a patch); the bash description and system prompt say so. The tools' code stays, behind `runtime.Options.FileTools` (off in the daemon; tests turn it on). `--tools Read`/`Write`/`Edit` and `Read(…)`/`Edit(…)` rules now name tools the model is not offered.
- Fixed (TUI): text the model wrote before a tool call stayed in the live area at the bottom while tool rows scrolled past it, and the next call's text ran on into it (`…the living matrix.I found a focused CLI gap…`). Each piece of text now goes into the transcript in order, above the call that follows it, and moves up with the conversation. While scrolled up, a dim `↓ N more lines below · PgDn or scroll down to follow` line shows there is more; a new turn follows the conversation again.

## [0.8.67] - 2026-12-12

- Fixed: a subagent's permission request was parked in an approval queue nothing in OnlyBash shows or decides, so the agent hung up to its 1 h limit (and `onlybash -p` with it). Subagents of a TUI conversation now ask you: the prompt opens in the TUI titled with the agent (`Edit file · @writer`). Tasks from the onlybash client (TUI, `-p`) and their subagents no longer use the approval queue at all: what needs permission is asked, or refused with the reason when nobody can be asked.

## [0.8.66] - 2026-12-12

- **Agents always run in the background.** Every `Agent(…)`/`task` call returns at once (`Backgrounded agent`), so the conversation stays usable while subagents work; their answers arrive as task notifications and wake the main agent. `onlybash -p` and subagents wait for their own background agents before answering, so print-mode results still include them. `/goal` is not judged while background agents work (it made the model start duplicate agents).
- TUI: the conversation scrolls with the mouse wheel and PgUp/PgDn (the TUI owns the screen, so the terminal's scrollback could not); scrolling stops at the top and bottom, and the view holds still while output arrives.

## [0.8.64] - 2026-12-12

- TUI: during a turn, commands that only show something or change a setting for the next turn (`/effort`, `/model`, `/help`, `/status`, `/context`, `/tasks`, `/btw`, …) run at once instead of waiting in the queue; queued prompts are one block set off from the transcript; the input bar hides its cursor while ↓ has the focus on the agent list; a narrow footer drops the cycling hint first so `← for agents` stays whole.
- Website: `npm run build` (and `dev`, `typecheck`) generates `src/data/providers.json` from the CLI's provider registry, so a fresh Netlify build no longer fails on the missing file.

## [0.8.61] - 2026-12-12

- **Conversations survive daemon restarts.** The per-user daemon saves its agents, sessions, tasks and events to `~/.onlybash/daemon/state.json` and reloads them, so `onlybash --resume ID`, `--continue` and `/resume` work after `onlybash restart`, `onlybash update` or the idle exit (they answered 404 before). A turn cut off by the stop is marked failed with the reason.
- Resuming a conversation uses the provider and model it started on, whatever the default is now: a conversation on an Anthropic gateway resumes there while you are signed in to ChatGPT with `"provider": "chatgpt"`. When that provider cannot be used any more (it was set only by environment variables), the error names it and the `config add-provider` command that saves it.
- `onlybash config add-provider NAME --api … --base-url … [--auth none] [--key-env VAR] [--model ID] [--use]` defines a provider in one step and lists its models to prove it answers.
- `onlybash config get KEY` shows the value in effect, its file and what it overrides (keys redacted); `config set|unset --project|--local` edit the project's settings files.
- `onlybash config check` validates every settings file (unknown keys and invalid values, with file and key) and says whether the provider is ready; `config set` refuses invalid values (an unknown `api`, `auth`, `permissions.defaultMode`, `mode`, a `baseUrl` without a scheme) before writing anything, and reminds you to `onlybash restart` when the daemon is running.
- `onlybash config init` with an existing settings file writes the annotated example to `~/.onlybash/settings.example.json` instead of refusing; the example now includes a keyless Anthropic gateway on `localhost:4000`.
- New guide: [docs/config-guide.md](docs/config-guide.md) (gateways, ChatGPT, several providers, per-project settings, checking and applying changes).
- Fixed: `"auth": "none"` (or `"optional"`) on an `anthropic` provider was ignored, and the daemon started with no provider ("api key is required"); a keyless Anthropic-compatible gateway now works. Tasks failing with "no model provider configured" now say why.

## [0.8.60] - 2026-12-12

- The agent (subagent) view no longer has its own renderer: it replays the agent's recorded task events through the main conversation's event handling and drawing code, so it always looks exactly like main, including after future changes to main (`TestAgentViewMatchesMain` holds them byte-equal).
- `task.completed` from the runtime now carries `elapsed_ms`, so turns are timed by the run, not by when a client saw the event.

## [0.8.59] - 2026-12-12

- The agent (subagent) view now draws the transcript exactly as the main conversation does: the `Thought for …` and `✻ … for … · tokens` lines around each finished turn, the call in flight with its ctrl+b hint (ctrl+b backgrounds the agent's shell), and the spinner and tip above the composer.

## [0.8.58] - 2026-12-12

- Fixed: `onlybash -p` hung forever when stdin was a pipe nobody wrote to (a harness, `sleep | onlybash -p …`). As in Claude Code, it now waits 3 s for the first byte, then warns and runs the prompt without stdin.
- Fixed: a follow-up typed into a session opened from the agents hub ran, but the view never showed the prompt or the reply; it now refreshes until the follow-up ends, and the follow-up uses the conversation's execution settings.

## [0.8.57] - 2026-12-12

- `/plan`, `/color`, `/tasks`, `/reload-skills` and `/doctor`, as in Claude Code.
- Fixed: a task started from the agents hub (or a reply sent there) ran without the conversation's execution settings (model, effort, budgets); a failed hub session showed "✗ Failed:" with no reason.
- `/keybindings` and `~/.onlybash/keybindings.json`: rebind TUI keys to actions or other keys, or disable them with `"none"`.
- **Website (`website/`).** A Next.js marketing site for OnlyBash: landing
  page, docs, contact (Telegram), terms and privacy, with light/dark themes,
  cpnui liquid-glass components, TanStack Query and per-page Markdown export.
- The working line shows `(Ns · ↓ N tokens)` once output arrives (or after 10s), as Claude Code does, instead of a timer from 0s.
- `/statusline` and the `statusLine` setting, as in Claude Code.
- Fixed: `theme` and `statusLine` in settings were dropped as Claude
  Code-only keys.
- `/permissions allow|ask|deny|remove <rule> [--user]` edits the rules.
- `/context` splits the context by category; `context.usage` events carry `breakdown`.
- Slash commands `/btw`, `/recap`, `/branch` (`/fork`), `/diff`, `/init`, `/resume`, `/rewind` and `/theme` (setting `theme`), as in Claude Code.
- `--setting-sources` limits which settings files supply permissions.
- Fixed: the daemon read project permission settings from its own working
  directory; it now reads the task's project. A committed project
  `settings.json` only narrows permissions (deny and ask rules); allow
  rules, `defaultMode` and `additionalDirectories` come from
  `settings.local.json` or user settings.

## [0.8.56] - 2026-12-12

- `/permissions` lists the permission rules in effect.
- `/context` shows a grid of the context in use, as in Claude Code.
- Slash commands `/effort`, `/add-dir` and `/copy`, as in Claude Code.

## [0.8.55] - 2026-12-12

- `--permission-prompt-tool` lets an MCP tool answer permission prompts, as in Claude Code.
- `--bare` runs a conversation in minimal mode, as in Claude Code.
- `--debug[=FILTER]` and `--debug-file PATH` log API calls and events, as in Claude Code.
- `--settings FILE|JSON` applies a model, provider and permission rules to one conversation.

## [0.8.54] - 2026-12-12

- `-w`/`--worktree [NAME]` starts the conversation in its own git worktree, as in Claude Code.
- `onlybash doctor` checks the installation, and `onlybash rm` takes a finished background session off the list, as in Claude Code.
- Global flags after a session id (`onlybash logs ID --server URL`) are read correctly for `rm` and `logs`.
- `--mcp-config` and `--strict-mcp-config` give a conversation its own MCP servers.
- `--disable-slash-commands` turns off the command menu, slash commands and skills.
- `--effort low|medium|high|xhigh|max` sets the reasoning effort sent to the provider.
- `--fork-session` and `--no-session-persistence` work as in Claude Code.
- `--tools`, `--include-partial-messages` and `--replay-user-messages` work as in Claude Code.

## [0.8.53] - 2026-12-12

- `--session-id UUID` starts a conversation under that id, refusing an invalid or used one as Claude Code does.
- `--add-dir DIR` lets the file tools use another folder for the conversation, and the system prompt names the folders.
- `onlybash -p --input-format stream-json --output-format stream-json --verbose` reads user messages from stdin, one per line, and runs each as a turn of the same session.
- `onlybash -p --json-schema SCHEMA` returns a result matching the schema, delivered through a `structured_output` tool; JSON output carries `structured_output`, as in Claude Code.
- `--fallback-model` names models to try when a turn's model is rate limited or failing; each switch emits a `model.fallback` event.
- `--allowedTools` / `--disallowedTools` (also `--allowed-tools` / `--disallowed-tools`) add permission rules for a conversation. A deny rule naming a whole tool, from the flag or from settings, removes that tool from the model's list.
- `--system-prompt`, `--append-system-prompt` and `--max-turns` work as Claude Code's; a run that hits the turn limit reports `error_max_turns` in JSON output.
- `onlybash -p --output-format json|stream-json` (with `--verbose` for `stream-json`) prints Claude Code's result object or its event stream; a failed task prints an `is_error` result and exits 1. `task.completed` events now carry `input_tokens` and `output_tokens`.

## [0.8.52] - 2026-12-12

- A subagent worktree that cannot be created no longer leaves a stray branch behind or reports "branch already exists" instead of the real error.

## [0.8.51] - 2026-12-12

- `onlybash logs <id|name>` prints that session's recent conversation as plain text, as `claude logs` does; with no session it still prints the daemon log.
- `/rename [name]`, `/export [file]` and `/background` work as Claude Code's: rename the conversation (a name is made from the first prompt when none is given), save it as plain text in the current folder, or send the session to the background and free the terminal.
- The system prompt follows Claude Code's sections (system, doing tasks, care with actions, tool use, tone, environment) in OnlyBash's own words. It states the permission mode, platform, date, model and whether the workspace is a git repository, and lists each tool in one line. Every tool and parameter has a full Claude Code-style description. See `docs/prompts.md`.

## [0.8.50] - 2026-12-12

- Launch idle or working sessions with `--bg` or `--background`, and name conversations with `-n` or `--name`. Idle project sessions appear in the agents hub.

## [0.8.49] - 2026-12-12

- `onlybash attach <id|name>` opens an existing session across projects. Ctrl+Z detaches from its running task.

## [0.8.48] - 2026-12-12

- `NO_COLOR=1` keeps the interactive terminal client available with color disabled.

## [0.8.47] - 2026-12-12

- `/help` opens a tabbed sheet with shortcuts, built-in commands and discovered skills. Pressing `?` on an empty prompt shows shortcuts beneath the composer.

## [0.8.46] - 2026-12-12

- Choosing a model with `/model` saves the provider and model for future conversations.

## [0.8.45] - 2026-12-12

- `onlybash stop <session_id>` and `onlybash kill <session_id>` stop work in that session and retain its transcript for resume.
- The ChatGPT model picker follows Codex account visibility and priority when listing models and choosing an automatic default.

## [0.8.44] - 2026-12-12

- Ctrl+S stashes the current conversation draft. Press it again on an empty prompt to restore the latest stash.

## [0.8.43] - 2026-12-12

- Long goal confirmations wrap underneath their text. A rate-limited goal explains the pause in the transcript and shows a retry prompt.

## [0.8.42] - 2026-12-12

- Positional prompts start a conversation. Use `-p` to print its result and supply additional input through stdin. The working indicator now animates when a turn starts after idle.

## [0.8.41] - 2026-12-12

- The agents hub supports double Ctrl+C to exit, session search, project grouping, pinning, group shortcuts, and multiline drafts with clear and restore.
- The goal confirmation appears directly under the command. A terminal model error pauses the goal, and the goal sheet shows its condition and how to resume.

## [0.8.40] - 2026-12-12

### Added

- Reopen conversations with `onlybash --continue` and `onlybash --resume [ID or name]`. Open the agent hub with `onlybash agents` or list active sessions with `onlybash agents --json`.
- Enter and Right open the selected agent hub session. A background refresh preserves the open transcript.
- The terminal input cursor stays visible while you type or wait.
- Queue messages and commands during a turn. Up edits queued input and Ctrl+X Ctrl+S interrupts the active task to send it.

## [0.8.39] - 2026-12-12

### Added

- **Project memory.** Local runs load user and project Markdown instructions.
  The `/memory` panel opens those files in your editor and toggles auto memory.
  Tab focuses the auto-memory switch, Space toggles it, and the folder action opens the notes directory.
  Agents can save learned project notes for future sessions with `auto_memory`.

## [0.8.37] - 2026-12-11

### Added

- **`onlybash config init`** writes a starter `~/.onlybash/settings.json`,
  only when there is none (mode 0600; `--print` shows it): good defaults,
  Claude Code's `permissions` block, and commented, disabled example
  providers (OpenAI-compatible gateway, local server, Anthropic-compatible
  gateway) using `"discoverModels": true`. `"$comment"` may be a list of
  lines, and may appear in `permissions`.
- **Claude Code `settings.json` parity.** Every Claude Code key loads:
  `apiKeyHelper` (top level), `availableModels`, `permissions` (`allow`,
  `ask`, `deny` rules, `defaultMode`, `additionalDirectories`,
  `disableBypassPermissionsMode`, `disableAutoMode`), and the aliases
  `autoCompactEnabled`, `autoCompactWindow`, `promptCacheTtl`; keys for
  features OnlyBash lacks are accepted and listed by `onlybash config`.
  Permission rules are enforced by the runtime (deny wins, then ask, then
  allow); new `dontAsk` mode; Claude Code's `default` mode name.
- **Claude Code environment variables.** Generic names are read as is
  (`ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_CUSTOM_HEADERS`,
  `ANTHROPIC_BETAS`, `ANTHROPIC_MODEL`, `API_TIMEOUT_MS`,
  `BASH_DEFAULT_TIMEOUT_MS`, `BASH_MAX_TIMEOUT_MS`, `BASH_MAX_OUTPUT_LENGTH`,
  `MCP_TOOL_TIMEOUT`, `MAX_MCP_OUTPUT_TOKENS`, `DISABLE_AUTO_COMPACT`,
  `DISABLE_COMPACT`, `ENABLE_PROMPT_CACHING_1H`, `FORCE_PROMPT_CACHING_5M`,
  `DISABLE_UPDATES`, `DEBUG` …); `CLAUDE_CODE_X`/`CLAUDE_X` are read as
  `ONLYBASH_X` (`ONLYBASH_MAX_RETRIES`, `ONLYBASH_EXTRA_BODY`,
  `ONLYBASH_SHELL`, `ONLYBASH_SHELL_PREFIX`, `ONLYBASH_ENV_FILE`,
  `ONLYBASH_MAX_TURNS`, `ONLYBASH_SUBAGENT_MODEL`,
  `ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH`, `ONLYBASH_CONFIG_DIR`, …).
  `onlybash config env [--all]` and the generated `docs/env-vars.md` map
  all 418 of Claude Code's variables.
- **Prices from settings or the provider**: `modelPricing` (top level or per
  provider, USD per million tokens) or the prices `/models` publishes
  (OpenRouter style).

### Changed

- **No built-in model details.** Model names, default models and prices
  are gone from the binary and `providers.json`: `/model` lists each
  provider's `<baseUrl>/models` in the provider's order, a new agent gets
  the first one unless settings name a model, and an unpriced model shows
  no cost. A request with no model fails with a message saying how to pick
  one. `docs/configuration.md` is rewritten around adding providers.

## [0.8.36] - 2026-12-11

### Added

- `scripts/cli-smoke.sh`: runs every CLI command once (settings, auth and
  MCP writes in a throwaway home) and prints PASS/FAIL per command.

### Fixed

- `send_message` to a session id could reach a different agent: a
  subagent spawned with that id as its `agent_id` matched first. Exact
  session ids now win, and `task` refuses session/task ids as `agent_id`.
- A background agent's "finished" notice no longer lands between a tool
  row and its result (it showed as the agent's "(No output)").
- `onlybash stop --help` and `restart --help` stopped or restarted the
  daemon; `status`, `restart`, `stop` and `logs` now print help.
- `onlybash logs` starts at a whole line.

## [0.8.35] - 2026-12-11

### Added

- **Permission modes**, Claude Code's, enforced by the runtime: `auto`,
  `manual`, `acceptEdits`, `plan` and `bypassPermissions`, cycled with
  shift+tab (bypass only with `--dangerously-skip-permissions`). Manual
  and accept-edits show Claude Code's permission prompt (Yes / Yes, and
  don't ask again … / No); "No" or esc stops the turn. Plan mode is
  read-only until the agent's plan is approved through the new
  `exit_plan_mode` tool. Subagents inherit the mode. API:
  `execution.permission_mode`, `PATCH /v1/sessions/{id}
  {"permission_mode"}`, the `permission.mode` event and question `kind`.
  `onlybash chat --permission-mode`.

## [0.8.34] - 2026-12-11

### Added

- **`send_message`**, Claude Code's SendMessage: message your subagents,
  the agent that spawned you, or another session on this machine. Without
  `to` it lists recipients (busy or idle). A busy recipient reads the
  message before its next model call; an idle one gets a new turn in its
  session, which its TUI picks up and streams (the inbox). Messages say who
  sent them and how to reply.

## [0.8.31] - 2026-12-11

### Added

- **Agents work in your project.** A run whose client sent its folder
  (the TUI always does) works there, as Claude Code does, instead of an
  empty session folder; its transcript and artifacts stay in the session
  folder. `"projectWorkspace": false` restores the old isolation.
- **Subagents work in git worktrees.** In a git repository each subagent
  gets its own worktree (`.onlybash/worktrees/agent-…`, ignored by git) on
  branch `onlybash/agent-…`, so parallel agents never collide. One left
  unchanged is removed with its branch; otherwise the parent is told the
  path and branch to merge. `task` takes `isolation: "worktree" | "none"`;
  `"subagentWorktrees": false` turns the default off.

## [0.8.30] - 2026-12-11

### Added

- **Parallel and background subagents**, as Claude Code's Agent tool:
  several `task` calls in one message run at once (results still in call
  order); `run_in_background: true` (alias of `wait: false`) returns at
  once. A background agent's answer reaches the parent as a
  `<task-notification>`: before its next model call if it is still
  working (a run that would end keeps going instead), or, when idle, the
  TUI starts a turn for it, as for background shells.

## [0.8.29] - 2026-12-11

### Added

- **`web_fetch` and `web_search`**, Claude Code's WebFetch and WebSearch:
  fetch a page (HTML to text, 15-minute cache, cross-host redirects
  reported) and answer a prompt about it with the agent's model; search
  with Brave (`BRAVE_API_KEY`), else Bing, else DuckDuckGo, with
  allowed/blocked domains. They run in the server; `"webTools": false`
  withholds them. See `docs/web-tools.md`.

## [0.8.28] - 2026-12-11

### Added

- **Agents hub**: `ctrl+r` renames a session in place and `space` opens a
  reply box that sends the next turn without leaving the hub, as Claude
  Code's. API: `PATCH /v1/sessions/{id}` `{"title":…}`; sessions carry
  `title`. `/exit` joins `/quit`.

## [0.8.27] - 2026-12-11

### Added

- **`/goal`**, as Claude Code's: set a condition, the agent works toward
  it, and after each turn the server checks it against the conversation
  (`POST /v1/sessions/{id}/goal/check`); not met → the reason goes back and
  the next turn starts; met → `✔ Goal achieved (… · N turns · N tokens)`.
  `◎ /goal active (5s)` above the prompt; esc pauses; `/goal clear`.
- **`/status`, `/config`, `/usage`**: Claude Code's tabbed Settings sheet
  (Status, Config, Usage, Stats).
- **`/mcp`** is Claude Code's MCP servers panel: grouped by scope, a page
  per server with View tools, Approve / Deny / Disable, Reconnect.

### Changed

- The footer no longer shows `ctx N%` or the cost, as Claude Code's: a
  warning appears past 80% of the auto-compact window; `/usage` has both.

## [0.8.26] - 2026-12-11

### Added

- **Start-up banner**: the block-letter ONLYBASH logo with "── THE
  BASH-POWERED WORKSPACE ──" beneath it, then version · model and the
  folder. Windows under 68 columns keep the small wordmark.

### Fixed

- A subagent's transcript view now looks exactly like the main
  conversation: `● Bash(…)` headers for each tool call with their `⎿`
  result blocks beneath (output lines, `Error: Exit code N` in red),
  instead of bare `⎿` previews.

## [0.8.25] - 2026-12-11

### Added

- **Background shells**, as Claude Code's: `bash` takes `run_in_background`
  and `description`; `ctrl+b` moves a running command to the background;
  new `shell_output` (with `block`) and `kill_shell` tools; the footer's
  `· N shells · ↓ to manage`, the Background dialog (list, shell page with
  output, `x` to stop), "· N shells still running" in the turn summary, and
  `● Background command "…" completed` notices that start a turn so the
  agent can react. API: `GET /v1/sessions/{id}/shells`, `GET
  /v1/shells/{id}`, `POST /v1/shells/{id}/kill`, `POST
  /v1/tasks/{id}/background`.

### Fixed

- Tool-call blocks no longer run together: the transcript layout puts one
  blank line before every `●` block (and `❯`, `✻`), whatever each renderer
  emits; the subagent view gets the same spacing.

## [0.8.24] - 2026-12-11

### Changed

- **`/skills`** is Claude Code's panel, not a list in the transcript: search
  (`/`), sort by tokens (`t`), and `space` to cycle a skill on → name-only →
  user-only → off; `esc` saves to `skillOverrides` ("Updated 1 skill in this
  project"). The runtime honours the overrides, which may also come from a
  project's Claude Code settings. `GET /v1/skills` reports each skill's `mode`.

## [0.8.23] - 2026-12-11

### Added

- **`ask_user_question`**, Claude Code's AskUserQuestion: the agent asks 1-4
  multiple-choice questions (free text always allowed) and waits. The TUI
  shows Claude Code's dialog (tabs, checkboxes, review, `Type something
  else`); Esc declines and ends the turn. Offered only to interactive
  clients' tasks (`metadata.interactive`), never to subagents. API:
  `POST /v1/approvals/{id}/answer`, events `question.asked` /
  `question.answered`, approvals of `kind` `question`.

## [0.8.22] - 2026-12-11

### Fixed

- A slash command typed with arguments (`/compact focus on X`, `/<skill>
  args`) runs on the first Enter; the menu used to swallow it.

### Added

- **Skills**, as in Claude Code. `SKILL.md` directories under
  `~/.onlybash/skills`, `~/.claude/skills`, `<project>/.onlybash/skills` and
  `<project>/.claude/skills` are offered to the model through a `skill` tool
  (name and description listed; instructions and files loaded on demand) and
  to the user as `/<name> [args]` slash commands. `/skills`, `onlybash skills`
  and `GET /v1/skills` list them.
- **MCP servers**, as in Claude Code: stdio and Streamable HTTP servers in
  `mcpServers` (user `~/.onlybash/settings.json`, local
  `.onlybash/settings.local.json`) or the project's `.mcp.json`, with
  `${VAR:-default}` expansion. Tools reach the model as `mcp__server__tool`.
  Project servers start only once approved (`enabledMcpjsonServers`,
  `enableAllProjectMcpServers`, `onlybash mcp approve`). `onlybash mcp
  add|add-json|list|get|remove|approve|deny`, `/mcp` and `GET /v1/mcp` manage
  and report them; the TUI notes failed servers at start-up.
- Tasks accept `metadata.project_dir`; the TUI sends its working directory so
  the per-user daemon gives runs that project's skills and servers.

## [0.8.21] - 2026-12-11

### Changed

- **Tool rows follow Claude Code.** `● Bash(…)` headers are clipped to the
  window with `…` instead of mid-command; the `⎿` block shows the command's
  real output (first line, up to 12 more, stderr in red, `(No output)`,
  `Error: Exit code N`) instead of `Command completed`; the turn summary
  names what was done (`Thought for 8s, listed 1 directory, ran 3 shell
  commands · 1 failed`).
- **Agent rows are event-driven.** The session emits `subagent.progress` for
  each tool call a child makes, and every `subagent.*` event carries the
  spawning `tool_call_id`; the TUI draws `● Agent(…)` from those events, so
  the row moves from `Initializing…` through the child's latest tool calls to
  `Done (N tool uses · Xk tokens · Ns)` in place.

### Added

- **Shell mode (`! <command>`).** `!` on an empty prompt switches the prompt
  to a magenta `!`; Enter runs the line in your shell, shows `! <command>`
  with its output, and passes the command and output to the model.

## [0.8.20] - 2026-12-11

### Added

- **`/autocompact` slider.** `/autocompact` with no argument opens an
  "Auto-compact window" sheet modelled on Claude Code's: `←/→` move a `▲`
  along `auto · 100k … 1m`, Enter saves the threshold, Esc leaves it
  unchanged. `/autocompact on|off|<tokens>` still sets it directly.
- **`/compact [instructions]`** summarises the conversation now
  (`POST /v1/sessions/{id}/compact`); automatic compaction runs at
  `autoCompactTokens` (default 400k).
- **Output cap** of 128,000 tokens per reply, configurable with
  `maxOutputTokens` / `ONLYBASH_MAX_OUTPUT_TOKENS`; a model with a lower
  limit is retried at it. Anthropic replies stream.
- **Prompt caching for every provider**: `cache_control` breakpoints
  (Anthropic, OpenRouter-style gateways), `prompt_cache_key` (OpenAI,
  ChatGPT), `x-grok-conv-id` (xAI). `DISABLE_PROMPT_CACHING` turns it off.

## [0.8.16] - 2026-12-11

### Fixed

- `/model` now changes the model the agent's turns use; requests used to
  carry the provider's default model (e.g. `gpt-5`) whatever was picked.
- The ChatGPT provider has no fixed default model: an agent created without
  one gets the first model the account's `/models` catalogue lists (plans
  differ; a free account offers only `codex-auto-review`).

### Changed

- The header shows an `onlyBash` wordmark instead of the mascot, and only the
  model (no mode or runtime). It is drawn at the window's width and follows
  `/model`.
- The footer no longer repeats the mode as an `[AUTONOMOUS]` chip.
- The first ctrl+c shows `Press Ctrl-C again to exit` in the footer.
- The agents hub follows Claude Code's layout: spacing between sections, a
  description under each group, the moved-to-background notice and the
  "different way to work" note above the prompt.

## [0.8.15] - 2026-12-11

### Fixed

- A failed turn's error is wrapped to the screen in the TUI instead of being
  cut off at the right edge.
- ChatGPT (Codex) errors name the cause: a model outside the plan's catalogue
  says so and points at `/model`; a refused session says to sign in again;
  other errors show the endpoint's code and message instead of raw JSON.

## [0.8.14] - 2026-12-11

### Added

- **Zero-setup start.** Bare `onlybash` opens the TUI. An installer
  (`curl -fsSL https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh | sh`)
  verifies the release checksum and installs to `~/.local/bin`.
  `onlybash update` self-updates the same way and restarts the daemon.
- **Per-user daemon**, modelled on Claude Code's background service: every
  `onlybash` of a user shares one `onlybash server --daemon`.
  - It is found through `~/.onlybash/daemon.lock` and started on demand. A
    start lock ensures concurrent clients spawn only one.
  - It listens on a random loopback port, requires the control key in
    `~/.onlybash/daemon/control.key`, and exits after `daemonIdleMinutes`
    (default 60) unused.
  - New commands: `onlybash status`, `restart`, `stop` and `logs`.
- **Settings files** like Claude Code's:
  - Layers: `~/.onlybash/settings.json`, project `./.onlybash/settings.json`
    and `settings.local.json`, and administrator `managed-settings.json`.
  - Keys are camelCase; an `env` block exports variables.
  - `onlybash config` shows the settings, `config providers` lists providers,
    `config set`/`unset` edit them.
- **Providers are data.** Built-ins live in an embedded
  `defaults/providers.json`; any field can be overridden and new providers
  added under `"providers"`.
  - Fields: `api`, `baseUrl`, `auth`, `apiKey`, `apiKeyEnv`, `apiKeyHelper`,
    `authHeader`, `headers`, `model`, `models`, `discoverModels`, `aliases`,
    `local`, `hidden`, `disabled`.
  - 20+ built-ins, including OpenCode Zen, Command Code, Gemini, xAI,
    Mistral, DeepSeek, Groq, OpenRouter, Ollama, LM Studio, vLLM and
    llama.cpp.
- **`onlybash auth`**: sign in to a ChatGPT subscription with OAuth, as the
  Codex CLI does.
  - It opens a browser, or prints a device code on a headless/SSH machine or
    with `--device-auth`.
  - Requests use the Codex Responses transport with `store:false`, and the
    token refreshes itself.
  - Key management: `auth login <provider>`, `auth logout` and `auth`, with
    keys stored masked-on-display in `~/.onlybash/auth.json` (0600).
- **`/model`** in the TUI lists every provider with its models underneath
  (live from `{baseUrl}/models` where enabled) and switches this session's
  agent. Backed by `GET /v1/models`. Agents now run on their own provider
  (`PATCH /v1/agents/{id}` with `provider`).

### Changed

- **Breaking for client commands:** with no `--server`, the CLI now uses the
  per-user daemon instead of `http://localhost:8080`. Pass
  `--server http://localhost:8080`, or set `ONLYBASH_SERVER` or settings
  `"server"`, to keep talking to a server you run yourself.
- The default data directory is `~/.onlybash` instead of `./.onlybash`.
- `ONLYBASH_PROVIDER` accepts any provider defined in settings; an unknown
  one fails with the list of known providers.

## [0.8.13] - 2026-12-11

### Changed

- **Renamed the project from EVRA to OnlyBash.** The repository is
  `github.com/jymchng/onlybash`, the Go module path is
  `github.com/jymchng/onlybash`, and the binary is `onlybash`
  (`cmd/onlybash`; `onlybash server`, `onlybash chat`, …).
  **Breaking:** every `EVRA_*` environment variable is now `ONLYBASH_*`
  (e.g. `ONLYBASH_PROVIDER`, `ONLYBASH_API_ADDR`, `ONLYBASH_DATA_DIR`), with no
  fallback. The default data directory is `.onlybash`, fabric subjects use the
  `onlybash.` prefix, ephemeral chat agents are `onlybash-cli`, and release
  archives are `onlybash_<version>_<os>_<arch>`. Captured evidence under
  `evidence/` and `research/` keeps the old name as recorded.

## [0.8.12] - 2026-12-11

### Changed

- Delegations render as `● Agent(<description>)`; a background spawn reports
  `Backgrounded agent (↓ to manage · ctrl+o to view)` and a waited-on child
  `Done`. The footer badge reads `← 1 agent` / `← N agents` / `← for agents`
  and counts sessions at work or awaiting input. The working spinner sits at
  column 0 with its tip under `⎿`, and long prompts wrap with a hanging indent.
- `Esc` interrupts the running turn, matching the footer hint.

### Fixed

- The agent hub never rendered (the view drew the transcript overlay instead).
- Footer mouse clicks never hit: spans were stored from a value-receiver
  `View`; the layout now returns them.
- `truncate` sliced bytes and could split UTF-8 characters.

### Added

- **Claude Code-style agent UX** (research and evidence in
  `research/claude-code-agent-ux/`). An agent panel under the footer lists
  `main` and every live subagent with its current activity, elapsed time and
  tokens; `↓` focuses it (`↑`/`↓`, `Enter` to view, `x` to stop or dismiss,
  `Esc` back, `Ctrl+X Ctrl+K` stops all). Viewing an agent shows its session
  transcript in place, titles the prompt rule with its description and sends
  typed follow-ups to it. Background completions are announced in the main
  transcript. `/tasks` opens a Running / Completed / Earlier sheet. `←` opens a
  rebuilt agent hub grouping sessions into Needs input / Working / Completed,
  with a prompt that starts a new session. Panel rows are clickable.
- **`subagent.started` / `subagent.finished` events** on the parent task's
  stream, with child task id, agent name, description, background flag, final
  state, elapsed time and error.
- The `task` tool accepts an optional `description`; child tasks carry
  `metadata.description` and `metadata.background`.

## [0.8.7] - 2026-12-11

### Added

- `@` mentions in the chat input: a filtered menu of agents (by name or id) and
  workspace files (by relative path), with Enter completing the token. Ephemeral
  `evra-cli` agents and session-internal files are filtered out.

## [0.8.3] - 2026-12-11

### Fixed

- Delegated child failures are no longer swallowed: a child that ends `FAILED`
  returns an error carrying its error text to the parent instead of an empty
  result, and a child that fails during setup now reports its outcome to the
  waiting parent rather than leaving the `task` call blocked.

## [0.8.0] - 2026-12-11

### Added

- **Subagent visibility.** `GET /v1/tasks/{task_id}/subagents` returns the
  child tasks a task spawned through the `task` tool (matched by
  `parent_task_id`), with `404` for an unknown parent and `{"subagents":[]}` for
  a task with no children. The client gains `Client.Subagents`, and the TUI
  gains `/subagents`, which lists the current task's children as state, agent
  id and the first line of input. TUI `task` tool calls now remember the
  delegated agent id from the event's `command` field.

## [0.6.0] - 2026-12-11

### Added

- **Conversation memory.** `evra chat` now continues one session across turns
  instead of starting a fresh one per message, so the model keeps its
  transcript — including the tool calls and subagents it spawned. Task
  submission accepts `session_id`; the API validates that the session exists
  and belongs to the same agent, and returns it on the task reference.
- **Prompt caching.** Anthropic requests mark the system prompt and the tool
  block with `cache_control: ephemeral`, so the stable prefix is billed at the
  cached rate on every later turn. Cache-aware pricing charges cached input at
  `Pricing.CacheReadPerMTok` (default: input rate), and OpenAI-compatible
  providers normalize usage so tokens reported as both prompt and cached are
  not billed twice.

## [0.3.1] - 2026-12-11

### Added

- Runtime subagent creation: the `task` tool delegates to another agent through
  the server delegator, which resolves the child by id or unique name or spawns
  a scoped child agent on the fly — parent's model, capabilities and sandbox,
  budgets halved (floored at safe minimums), a linked child task with
  `parent_task_id`, a depth cap of 4 and cancellation propagation. Children
  never inherit the parent's transcript or credentials.

## [0.1.4] - 2026-12-10

### Fixed

- The sandbox no longer rejects commands containing URLs: `curl
  http://localhost:8000/shorten` was misread as a filesystem path escape, which
  prevented agents from testing their own servers. Filesystem confinement is
  unchanged and covered by new regression tests.
- Model providers now use a bounded default HTTP timeout (5 minutes). Without
  it, a stalled provider consumed the entire run budget and tasks failed with
  `budget exceeded` after one or two turns.
- `evra task watch` prints token usage and spend in its cost line, matching the
  interactive client.

## [0.1.2] - 2026-12-10

### Fixed

- `Config.Redacted` now redacts database credentials properly (it previously
  left the password in place when truncating at `@`).
- A task cancelled during session setup ends `CANCELLED`, not `FAILED`.
- A provider failure now persists `FAILED` reliably instead of leaving the task
  `RUNNING`.
- The executor's completion event carries `output`, so clients can render the
  answer from the stream.
- Windows and macOS cross-builds work: process-group handling is build-tagged.

## [0.1.0] - 2026-12-10

### Changed

- `evra task watch` and the TUI share the Claude Code visual language: tool
  lines with `⏺`, a dim `Thought for Ns, N tool calls` status line, `●` answers
  and a `✻ <verb> for Ns` cost line.
- The task executor owns terminal state transitions; the runtime only annotates
  the task cursor.

### Fixed

- Executor no longer cancels a task's run context when submission returns.
- Task version tracking now mirrors the store's compare-and-swap result.
- Sandbox root is the session workspace, keeping `memory/transcript.json`
  outside shell reach while letting `bash` operate normally.
- Fabric unregistration marks a session stopped instead of deleting it, so
  repeated closes return `409` rather than `404`.
- Server shutdown cancels and drains in-flight tasks before closing the store.
- Dependency graph is pinned through `tools.go` so `go mod tidy` cannot strip
  packages that are only imported by in-flight branches.

### Added

- Agent API: agents, sessions, tasks, events (with SSE streaming), artifacts,
  approvals and fabric discovery endpoints.
- Runtime: minimal system prompt, general-purpose Bash tool, editable
  `transcript.json`, resource meter, checkpointing and cancellation.
- Model provider abstraction with Anthropic, OpenAI-compatible and scripted
  fake providers.
- Distributed Agent Session Fabric: AMP envelope, location-transparent routing,
  in-process and NATS JetStream transports, lease-based registry with heartbeats
  and sweeper.
- Persistence: in-memory store and PostgreSQL store behind one interface.
- Sandbox execution: local process and Docker executors with resource limits.
- CLI: `server`, `run`, `chat`, `agent`, `task`, `session` commands.
- Claude-Code-styled terminal client (`evra chat`, `evra run`).
- Documentation: architecture, API, protocol and TUI specifications.

### Documentation

- Architecture, protocol, API, TUI, implementation contract, branching/release,
  deployment, operations, lifecycle and extension guides.
- CI on `dev`/`main` plus tag-driven release workflow publishing cross-compiled
  binaries.
- **Responsive pager (P93/P95):** keeps previous/next arrows and the complete direct-select dot pill centered as a compact group; the pager remains a single row at narrow widths, with dots scrolling only if the group exceeds available space.
- **Goal scene removal (P94):** removed the Goal showcase from docs and Markdown; regenerated 12 scenes / 23 frames and removed stale Goal PNGs. `/goal` command reference remains.

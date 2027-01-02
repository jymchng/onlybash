# The "Fixed" entries of Claude Code 2.1.341 to 2.1.353, one by one (card #538)

Read on 30 December 2026 in the [public changelog](https://github.com/anthropics/claude-code/blob/main/CHANGELOG.md); its newest
version on 31 December was still 2.1.358. Card #518 had read 2.1.353 to 2.1.358 entry by entry, and of 2.1.341 to 2.1.352 only what was added and changed, not these
corrections. Each is a fault that Claude Code had. The question here: does OnlyBash have it?

- **has**: OnlyBash does the right thing, seen in the built program or in the test named.
- **lacks**, **lacked**, **partly**: it does not; "lacked" was built with this card.
- **stricter**: it asks or refuses where Claude Code no longer does.
- **on purpose**, **does not apply**, **on hold**: with the reason.
- **not tried**: it could happen here too, and nobody looked. That is no "has".

| Status | Entries |
| --- | --- |
| not tried | 199 |
| does not apply | 117 |
| has | 37 |
| lacks | 2 |
| partly | 2 |
| on purpose | 2 |
| stricter | 2 |
| on hold | 1 |
| lacked | 2 |
| same there | 1 |
| together | 365 |

## Looked at

| No. | Version | Entry | Status | Seen |
| --- | --- | --- | --- | --- |
| 2 | 2.1.353 | a plugin's settings, secrets and data being deleted before managed `pluginRedirects` could move the … | on hold | `pluginRedirects`, card #523 |
| 3 | 2.1.353 | subagents starting in an empty folder after the folder Claude Code was started in is renamed or removed | has | a renamed folder is still the one commands run in |
| 5 | 2.1.353 | `find` commands in the Bash tool that use both `-prune` and `-delete` deleting files in the pruned … | partly | GNU `find` refuses the command itself, nothing was deleted; the `find` of macOS and BSD would delete, and OnlyBash does not refuse it there |
| 16 | 2.1.353 | every later message in a conversation failing with an API error after Claude made a tool call with very … | has | a 400 level deep argument is refused, the next message works |
| 17 | 2.1.353 | every turn failing with a 400 error when the system prompt was only whitespace | has | a request with the usual prompt |
| 18 | 2.1.353 | Claude writing made-up tool calls and test results when all tools are turned off with `--tools ""` | has | the request has no tools |
| 38 | 2.1.353 | holding Enter after `/plugin`, `/plugin enable`, `/plugin disable` or Uninstall accidentally installing … | has | Enter four times: `/plugin` stays on its first tab |
| 39 | 2.1.353 | `claude plugin install --config` saying only "already installed" after it saved new option values | on purpose | installing needs a terminal, where a person reads what the plugin runs; values: `onlybash plugin configure` |
| 40 | 2.1.353 | `claude plugin validate --strict` passing a `commands`, `outputStyles` or `workflows` file in … | lacked | `--strict` was an unknown flag and `x.txt` became `/pl:x.txt`; built in the PR about plugins |
| 45 | 2.1.353 | Bash commands never running where a login file such as `~/.bash_profile` starts another shell with … | has | `exec dash` in `~/.bash_profile`: commands run |
| 51 | 2.1.353 | background sessions being unable to edit files in a git repository with no commits; they now edit the … | lacks | `-w` in a repository without commits fails with git's own words; there it works without a worktree |
| 52 | 2.1.353 | `ultrathink` being ignored when the prompt starts with a file path | lacks | `ultrathink` is a word like any other here |
| 63 | 2.1.353 | links such as `http://localhost:3000` breaking when Chinese, Japanese or Korean text follows the port, … | has | the text after the port is shown as sent; whether the link ends before it was not checked |
| 64 | 2.1.353 | vim mode treating a Latin word and the Japanese, Chinese or Korean text next to it as one word | has | read: letters of each script are words of their own (`internal/tui/vim.go`) |
| 74 | 2.1.352 | `builtin: not found` lines in Bash output when `CLAUDE_CODE_SHELL` is a wrapper script that starts a … | has | a wrapper around `sh` as `ONLYBASH_SHELL`: commands run |
| 75 | 2.1.352 | Bash commands that set a shell variable, such as `X=1; ls`, briefly asking for permission (or being … | stricter | `X=1; ls` asks in manual mode, and `ls` alone does not. Not changed: it would loosen a check |
| 78 | 2.1.352 | a message being lost when you sent it after `/clear` while Claude was working | has | the message goes to the new conversation |
| 79 | 2.1.352 | Claude being told that a command or edit was rejected when you pressed Esc after it had started, which … | has | the screen says Interrupted, the next message is answered; what the model is told was not read |
| 81 | 2.1.352 | `claude -p` results holding only the last part of Claude's answer, or nothing when the reply ends in … | same there | an answer whose last part is only thinking gives an empty result, in 2.1.355 too |
| 83 | 2.1.352 | `claude purge` deleting the sessions of another project with a similar path, such as `my_app` when … | has | `purge` of my-app leaves my_app (`internal/server/purge_test.go`) |
| 108 | 2.1.352 | `/goal` running past a turn limit such as "or stop after 20 turns", or stopping short of it | has | a limit in the condition ends the goal and is said (`internal/tui/small_gaps_test.go`); with `-p`: built in the PR about `/goal` |
| 112 | 2.1.352 | `/compact` and auto-compaction erasing the messages on screen in the classic renderer; they now stay in … | does not apply | there is only the full screen |
| 114 | 2.1.352 | the `/` menu closing when typing a command or skill name with accented, Japanese, Chinese, Korean or … | has | the menu stays open and says that no command matches "/é" |
| 126 | 2.1.352 | `claude -p --input-format stream-json` failing with "This model does not support assistant message … | has | the empty message gets an error as its result, the next one is answered |
| 128 | 2.1.349 | Bash commands over 10,000 characters being blocked or asked about because a quoted heredoc, such as a … | stricter | a quoted heredoc that only names a command of a `deny` rule is refused, also a short one. Not changed: it would loosen a check |
| 133 | 2.1.349 | Claude Code turning written unicode escapes such as `\u00e9` into characters in files, edits and commands | has | `\u00e9` is written as it stands |
| 137 | 2.1.349 | lines missing on screen outside fullscreen when a reply was retried after an API error, or arrived while … | does not apply | there is only the full screen |
| 138 | 2.1.349 | text typed while the rewind menu is open getting lost or moving the menu's selection: it now closes the … | has | the letters go into the prompt and the list closes |
| 139 | 2.1.349 | several lines pasted into an answer to Claude's question showing as one line with `�` between them | partly | the model gets three lines; the answer's row shows only two of them while you type |
| 149 | 2.1.349 | skills and agents not loading from trusted folders listed in `permissions.additionalDirectories` in … | has | the skill of a folder given with `--add-dir` runs |
| 151 | 2.1.349 | an MCP server losing all its tools when one tool is malformed, on Bedrock, Vertex and Foundry, with API … | has | the good tool stays, `mcp list` names the bad one |
| 162 | 2.1.349 | `/code-review` saying nothing about a mistyped flag such as `--fixx`; it now names the flag and lists … | has | exit 1 with the list of flags |
| 172 | 2.1.348 | messages typed during `/compact` or a `!` command being sent as separate turns, one per message | lacked | a message typed during a `!` command started at once, before the command's output was there. Built on 2 January 2027 ([together](together/README.md)) |
| 187 | 2.1.348 | tall tables losing or repeating text in scrollback outside fullscreen when their column widths changed … | does not apply | there is only the full screen |
| 188 | 2.1.348 | undo (`Ctrl+_`) removing typed text along with a paste, completion or history pick, and doing nothing … | has | the typed words stay, the paste goes |
| 189 | 2.1.348 | a half-written prompt being lost when you pressed `↑` and then opened a dialog or `Ctrl+O`, and `↑` … | has | the draft is back after `Ctrl+O` and `↓` |
| 190 | 2.1.348 | a stashed `!` or `/` command returning to the prompt by itself and running with the next line typed; it … | has | they wait for `Ctrl+S`. The other half, that a plain draft comes back by itself, was missing: built in the PR about the stash |
| 197 | 2.1.348 | some workflows failing immediately with the error "parallel() expects an array of functions, not … | does not apply | an error of its own workflow scripts |
| 199 | 2.1.348 | Bash commands sometimes running in the wrong folder when a shell startup file, such as `.bash_profile`, … | has | `cd /` in it: commands run in the project |
| 208 | 2.1.348 | `CLAUDE_CODE_MAX_TOOL_USE_CONCURRENCY` not limiting how many of a reply's tool calls run at once | has | `ONLYBASH_MAX_TOOL_USE_CONCURRENCY` (`internal/runtime/parallel_tools_test.go`) |
| 211 | 2.1.348 | `/permissions` and `/config` saying that a change was made when the settings file couldn't be written | has | a file that cannot be written: "not saved, nothing was changed", exit 1 |
| 234 | 2.1.347 | prices such as `$20` in skills and commands being overwritten by arguments; `$N` is now one digit, so … | has | `$20` stays, `$ARGUMENTS[10]` is the eleventh |
| 240 | 2.1.347 | Enter, pressed to send a message at startup, accepting the offer to try fullscreen instead, which … | does not apply | there is only the full screen |
| 247 | 2.1.347 | a repository's git hooks no longer running after Claude Code makes a worktree, if its `core.hooksPath` … | has | the hook in `~/hk` runs in the worktree |
| 269 | 2.1.346 | picking a built-in command such as `/login` in the `/` menu running a skill of the same name | on purpose | a skill goes before a built-in command of its name |
| 271 | 2.1.346 | Claude not getting a folder's `AGENTS.md` after you `/cd` into it, and `InstructionsLoaded` hooks not … | has | the file of a subfolder is read with the first file there; `/cd` was not tried |
| 276 | 2.1.346 | an organization's effort cap of `low` or `medium` not applying when `CLAUDE_CODE_EFFORT_LEVEL` is `auto` … | has | `maxEffortLevel` holds for every way to set the effort (`internal/server/restrict_test.go`) |
| 283 | 2.1.346 | `cp` and `sed` asking for permission to edit files in skill, agent, command and `--plugin-dir` folders … | has | `cp` out of a skill folder runs in accept-edits mode |
| 285 | 2.1.346 | `claude purge` reporting success when it can't read a transcript folder; it now lists the folder and … | has | what cannot be read is named, exit 1 |
| 308 | 2.1.345 | rules in `~/.claude/rules` being ignored when that folder has a link that Claude Code can't read | has | the other rules are read, the broken link is named |
| 318 | 2.1.345 | "Unknown skill" errors when Claude calls a skill it just saved with Write or Edit in an existing skills … | has | the skill runs with the next message |
| 332 | 2.1.341 | sessions starting in auto mode when `"defaultMode": "default"` is at the top level of your managed or … | has | manual mode |
| 343 | 2.1.341 | `claude -p` printing a blank line, instead of the error, when a built-in command such as `/compact` fails | has | `/compact` with nothing to do says so, exit 0, as 2.1.355 does |
| 353 | 2.1.341 | Claude Code sometimes undoing another program's edit to `settings.json`, and deleting mistyped … | has | a mistyped rule stays in the file; two programs writing at once was not tried; a file with an unknown key is not written at all |

## Does not apply

**MacOS only: a sandbox, screen reader or service OnlyBash does not have** (13)

- 1. 2.1.353: an invalid managed `sandbox` value, such as `false`, turning the sandbox on and blocking …
- 68. 2.1.353: VoiceOver skipping some short replies in screen reader mode in macOS Terminal
- 69. 2.1.353: VoiceOver reading only part of the first `/` or `@` suggestion you arrow to in screen …
- 70. 2.1.353: VoiceOver not saying the new permission mode in screen reader mode in macOS Terminal, …
- 71. 2.1.353: NVDA skipping parts of yes/no questions in screen reader mode on Windows
- 122. 2.1.352: `/sandbox exclude` being refused when `--settings` turns the sandbox on, and `claude …`
- 130. 2.1.349: `$PWD` in double-quoted shell aliases expanding to `/` with the sandbox on (macOS and …
- 194. 2.1.348: `git-subdir` plugins in private repositories failing to install on macOS when Apple's git …
- 200. 2.1.348: a symlinked `.git/hooks` or settings file sometimes being deleted after a sandboxed …
- 248. 2.1.347: teammates in tmux and iTerm2 panes leaving their team when you press `←` there or run …
- 325. 2.1.345: macOS asking for access to your folders for no clear reason when you start Claude Code in …
- 339. 2.1.341: background sessions on macOS losing their sign-in and network access after you log out of …
- 355. 2.1.341: settings in a macOS managed preferences profile being ignored when they're under a …

**Cloud sessions, Remote Control or Anthropic's gateway** (21)

- 4. 2.1.353: `--teleport` refusing to switch to a cloud session's branch after a push from elsewhere, …
- 30. 2.1.353: Claude Desktop's Code tab and cloud sessions saying nothing when automatic compaction …
- 54. 2.1.353: Claude missing cloud scheduled tasks past the first 20 when listing them
- 95. 2.1.352: Claude apps gateway sessions defaulting to Opus 4.7 and Sonnet 4.6 instead of the newest …
- 105. 2.1.352: cloud sessions starting a turn by themselves right after you press Stop because a …
- 106. 2.1.352: Remote Control messages going unanswered while the `/remote-control` dialog was open, and …
- 129. 2.1.349: messages failing on Amazon Bedrock and Google Cloud's Agent Platform when no Opus model …
- 147. 2.1.349: cloud session restarts leaving background agents stopped if you had written to Claude …
- 159. 2.1.349: `/web-setup` uploading an expiring GitHub CLI token that cloud sessions can't renew. It …
- 160. 2.1.349: a scheduled task's cloud run being shown as failed after you cancelled it
- 166. 2.1.349: OpenTelemetry metrics leaving out background requests and replies cut off at a Claude …
- 182. 2.1.348: rewinds in cloud and `claude remote-control` sessions: one to before a `/compact` came …
- 206. 2.1.348: the `anthropic-user-profile-id` custom header having no effect on Amazon Bedrock, also …
- 210. 2.1.348: `/code-review <number>` reviewing the checked-out branch instead of that pull request in …
- 242. 2.1.347: Esc while `/ultrareview` starts saying "cancelled" when the review still ran and could …
- 261. 2.1.346: cloud and self-hosted sessions sometimes running an old message again after you press …
- 280. 2.1.346: an extra billed request at startup when `ANTHROPIC_AUTH_TOKEN` holds a Claude apps …
- 331. 2.1.345: cloud and Remote Control sessions sometimes waiting forever on a permission prompt, …
- 358. 2.1.341: `claude --teleport` not accepting session links, and `/teleport` asking you to sign in …
- 359. 2.1.341: `/code-review` not following a repository's REVIEW.md in cloud sessions
- 360. 2.1.341: cloud sessions sometimes leaving a message unanswered, ignoring Stop, or bringing back a …

**The Read, Edit, Grep, Glob, notebook or Monitor tool (P58)** (14)

- 8. 2.1.353: Claude overwriting your saved edits to a small file after you @-mentioned other lines of …
- 22. 2.1.353: Claude not using an MCP web search or fetch tool in auto mode when settings deny the …
- 47. 2.1.353: Grep and Glob answering "No files found" when the session's folder, or a network or WSL …
- 117. 2.1.352: Grep on macOS repeating a finished search, and sometimes losing its matches, when a file …
- 135. 2.1.349: Claude overwriting an edit that you had saved in a small file when you @-mentioned other …
- 156. 2.1.349: sandboxed Monitor tool commands always asking for permission when …
- 183. 2.1.348: Claude being able to overwrite a notebook that it hadn't seen, or any file on older …
- 209. 2.1.348: the Read tool showing garbled text for many UTF-16 files that have no byte-order mark
- 230. 2.1.347: Claude deleting or overwriting the wrong cells in Jupyter notebooks whose cells have no …
- 264. 2.1.346: Claude sometimes undoing your edits to a file it wrote, after you mention only some lines …
- 267. 2.1.346: Grep missing matches at the end of a line in files with Windows (CRLF) line endings
- 268. 2.1.346: Claude not being able to read part of a Jupyter notebook that's too large to read whole
- 319. 2.1.345: auto mode blocking ordinary work as if it were a way around tools that Claude Code itself …
- 322. 2.1.345: high memory use at each prompt in sessions where Claude edits very large files

**One provider's or one Claude model's own requests** (15)

- 21. 2.1.353: auto mode denying some actions because its safety check failed when it ran on Opus 5
- 96. 2.1.352: the Default, `opus` and `sonnet` models failing every turn when an `ANTHROPIC_BASE_URL` …
- 97. 2.1.352: `claude --agent` failing on the Claude API, Bedrock, Vertex and Foundry when the agent's …
- 99. 2.1.352: `CLAUDE_CODE_EXTRA_BODY` failing all prompts when it turns thinking off on a model that …
- 169. 2.1.348: every message failing on newer models behind a gateway or cloud proxy that refuses a new …
- 180. 2.1.348: resumed sessions outside auto mode failing with a 400 at every message when a non-Claude …
- 205. 2.1.348: dated model IDs such as `claude-haiku-4-5-20251001` failing on Microsoft Foundry when the …
- 241. 2.1.347: every turn failing after `/effort` or a compaction behind a gateway that drops or …
- 274. 2.1.346: earlier thinking and the prompt cache being lost when you resume a conversation behind a …
- 289. 2.1.346: web search failing with a 400 error on Vertex AI when Claude Code doesn't recognize the …
- 290. 2.1.346: requests with tools failing on Bedrock when the endpoint refuses the …
- 301. 2.1.345: `/model` on Bedrock, Vertex and Foundry leaving you on a model that your account can't …
- 329. 2.1.345: an `opusplan` row from the `modelPicker` setting not showing in `/model`
- 344. 2.1.341: `/model` and `/fast` sometimes saying that fast mode is on when it isn't
- 356. 2.1.341: Vertex requests being refused since 2.1.340 when your credential file names your own …

**An account or plan at Anthropic, claude.ai** (22)

- 41. 2.1.353: sometimes being signed out after pressing Ctrl+C at startup, or holding it to quit on …
- 42. 2.1.353: the saved login not being picked up at startup on macOS when `CLAUDE_CONFIG_DIR` is set …
- 43. 2.1.353: Claude Code staying on the Team plan until the next `/login` after an organization moved …
- 44. 2.1.353: organization policy and managed settings not loading behind proxies that reset …
- 89. 2.1.352: being signed out when another program starts Claude Code and stops it right after its …
- 90. 2.1.352: skills synced from claude.ai failing with "Unknown skill" after another session renewed …
- 91. 2.1.352: claude.ai connectors still showing as needing authentication in new sessions after you …
- 92. 2.1.352: an expired claude.ai login showing "This session belongs to another account" when a …
- 93. 2.1.352: an ended subscription being reported as "Your organization has disabled Claude …
- 94. 2.1.352: some subscription logins showing as "Claude API", and messages blaming your organization …
- 120. 2.1.352: server-managed `autoCompactWindow` being ignored in sessions that start without cached …
- 127. 2.1.352: `claude setup-token` printing its token with a line break in narrow terminals, which made …
- 144. 2.1.349: subagents losing a very large starting prompt to auto-compaction, and a `/login` to …
- 154. 2.1.349: `claude plugin test` losing the end of a long report, which could hide the totals or show …
- 161. 2.1.349: Team and Enterprise members with a payment past due, an ended plan or no Claude Code seat …
- 184. 2.1.348: Claude Code signing you out of the GitHub CLI (`gh` 2.103+) by stopping a `gh` call while …
- 203. 2.1.348: a claude.ai connector being hidden in interactive sessions by a plugin's MCP server at …
- 236. 2.1.347: sessions with `--plugin-dir`, `--mcp-config` or `--agents` still being refused after an …
- 243. 2.1.347: `/cost` and the status line reporting a prompt cache miss that didn't happen after Claude …
- 279. 2.1.346: `claude plugin eval` in a terminal using an `ANTHROPIC_API_KEY` that you declined, …
- 302. 2.1.345: `/model` showing and running the wrong default model for Enterprise members who had saved …
- 354. 2.1.341: MDM and `managed-settings.json` rules, except `cleanupPeriodDays`, being ignored when …

**The desktop app, VS Code, an IDE, Chrome, mods** (23)

- 46. 2.1.353: every Bash command in the desktop app's Code tab waiting again for slow login files such …
- 72. 2.1.352: Claude in Chrome replacing a page you were filling in more often than before when you …
- 88. 2.1.352: Claude Desktop sessions overwriting the signed-in account in `~/.claude.json`, which …
- 119. 2.1.352: plugins enabled by server-managed settings loading without their MCP servers, skills or …
- 136. 2.1.349: sessions forked in VS Code or with the Agent SDK's `forkSession()` losing earlier …
- 140. 2.1.349: the IDE's open file or selected lines disappearing from the prompt when MCP servers …
- 141. 2.1.349: Claude sometimes applying a queued request to a file that you opened in the IDE after …
- 142. 2.1.349: Claude sometimes ignoring a request typed right after a pasted email that ends in a …
- 167. 2.1.349: some Claude Desktop sessions sending telemetry without the `OTEL_RESOURCE_ATTRIBUTES` …
- 213. 2.1.348: Claude in Chrome setup waiting forever, and `/chrome` showing the installed extension as …
- 253. 2.1.347: `/design-sync` leaving out some fonts, components and docs, and cropping some toasts and …
- 256. 2.1.347: for mods: messages that a compaction hook removed came back on resume, tool calls from …
- 265. 2.1.346: changes you make in VS Code's diff being dropped when you answer Yes in the terminal, and …
- 281. 2.1.346: `/desktop` failing when you run it before your first message
- 288. 2.1.346: mods' floating boxes covering warnings and queued messages, and clicks landing on the …
- 328. 2.1.345: `/voice on` being refused as an unknown mode
- 333. 2.1.341: plugins and skills from your claude.ai account not syncing when `DISABLE_TELEMETRY` or …
- 341. 2.1.341: "Always allow" rules being asked for again after you accept a plan in the desktop app or …
- 346. 2.1.341: Claude working outside its worktree after you rewind or edit a message in the desktop app
- 347. 2.1.341: Claude's `pkill` commands on macOS sometimes ending other sessions in the desktop app
- 352. 2.1.341: failed Xcode, Swift and Android Gradle test runs not being marked as failed when their …
- 357. 2.1.341: Bedrock requests failing in the desktop app on networks that need a proxy, when your AWS …
- 361. 2.1.341: Claude in Chrome switching to another session's browser, and saying that no browser is …

**Npm installs and the program's own installer** (4)

- 53. 2.1.353: `claude install` reporting success when interrupted with Ctrl+C (it now exits with code …
- 76. 2.1.352: npm updates replacing a working Claude Code with one that doesn't start when the download …
- 244. 2.1.347: the red "Auto-update failed" line staying until you quit, even after a later update check …
- 294. 2.1.345: `npm install` on Node.js 18 and 20 installing 2.1.197, a version from June: unless you …

## Not tried

| No. | Version | Entry |
| --- | --- | --- |
| 6 | 2.1.353 | `/rewind` overwriting or deleting files that only the previous conversation edited, after `/resume` into … |
| 7 | 2.1.353 | `/rewind` restoring the wrong text on macOS and Windows after resuming a compacted session without a … |
| 9 | 2.1.353 | `claude purge` deleting memory and other files shared with a similarly named project (it now leaves and … |
| 10 | 2.1.353 | sandboxed commands losing the end of an HTTPS download when the server closes the connection first, as … |
| 11 | 2.1.353 | a queued message, a background task's report or an active `/goal` restarting work you had stopped, on … |
| 12 | 2.1.353 | background commands being stopped when the terminal is closed while a session is still moving to the … |
| 13 | 2.1.353 | Claude missing finished background commands and agent results when you stop background agents with … |
| 14 | 2.1.353 | `claude -p` and the SDK returning an empty result when a reply switched to a fallback model partway … |
| 15 | 2.1.353 | `structured_output` missing from `claude -p --output-format json --json-schema` when background work or … |
| 19 | 2.1.353 | Claude being told you refused every queued tool call when you said No to one, and, in the desktop app … |
| 20 | 2.1.353 | tool calls that Claude put after a short `sleep` or Playwright's `browser_wait_for` running before the … |
| 23 | 2.1.353 | file reads and searches that Claude had lined up but not started still asking for approval after you … |
| 24 | 2.1.353 | auto mode refusing a tool call once, so that Claude had to send it again, after a hook changed that call … |
| 25 | 2.1.353 | permission prompts not showing why auto mode asked about a file, Chrome or a workflow |
| 26 | 2.1.353 | `SubagentStop` hooks being unable to block a subagent that reports through `SubagentHandback` (up to … |
| 27 | 2.1.353 | `FileChanged` hooks no longer firing for their `matcher` files after a Bash command ended in a folder … |
| 28 | 2.1.353 | attached images and files being dropped ahead of newer tool screenshots in long sessions on Bedrock, … |
| 29 | 2.1.353 | idle compaction repeating after every pause, while freeing almost nothing, in sessions with many tools … |
| 31 | 2.1.353 | MCP tool calls failing with "transport dropped mid-call" or "connection closed" when only an HTTP … |
| 32 | 2.1.353 | Claude Code not reconnecting to HTTP MCP servers that answer with errors such as "Invalid session ID" … |
| 33 | 2.1.353 | a case where an MCP tool call could run twice after an HTTP server rejected another request's credentials |
| 34 | 2.1.353 | the debug log missing stderr from connected local (stdio) MCP servers |
| 35 | 2.1.353 | MCP tool list changes being missed while a tool call started just after the server connected was … |
| 36 | 2.1.353 | Stop not ending an MCP tool call waiting for its server to restart, or, in cloud, SDK and Remote Control … |
| 37 | 2.1.353 | marketplace and plugin installs and updates failing when git is set up for Git LFS but `git-lfs` is … |
| 48 | 2.1.353 | web searches failing when Claude wrote an allowed or blocked site as a URL or with a leading wildcard, … |
| 49 | 2.1.353 | WebFetch not saying that it had switched an `http://` address to HTTPS when the site refused the … |
| 50 | 2.1.353 | `@` finding no files after running `/clear` while a large repository was being indexed, or when a folder … |
| 55 | 2.1.353 | `/run-skill-generator` missing an app's existing run skill when started from the root of a monorepo |
| 56 | 2.1.353 | the "bash output unavailable" notice blaming another Claude Code process for every failed read |
| 57 | 2.1.353 | a subagent with `memory` and `isolation: worktree` leaving an empty memory folder in the parent … |
| 58 | 2.1.353 | the sandbox's network prompt going missing after a queued command or message, or a teammate's report, … |
| 59 | 2.1.353 | a fullscreen crash when clicking the blocked command, resizing the window or opening a background … |
| 60 | 2.1.353 | `claude agents` cutting long questions to one line, and a background session's second question … |
| 61 | 2.1.353 | instructions meant for Claude showing in the output of commands whose network access the sandbox … |
| 62 | 2.1.353 | washed-out colors in WSL sessions started from Windows Terminal |
| 65 | 2.1.353 | `/diff` counting an extra blank line for each file Claude created, and cutting long repository names in … |
| 66 | 2.1.353 | fullscreen mode scrolling on mouse moves in urxvt after the wheel was turned, and a blank row under … |
| 67 | 2.1.353 | `/stats` bullets not matching the chart's colors, and inline code in replies ignoring a custom theme's … |
| 73 | 2.1.352 | git commands asking every time below a home folder that is a git repository: the prompt now names a … |
| 77 | 2.1.352 | headless, SDK and cloud sessions losing their earlier conversation on resume, for example after an empty … |
| 80 | 2.1.352 | workflow agents starting over from the beginning after a usage limit reset, or when you resumed the … |
| 82 | 2.1.352 | removing a worktree deleting the files of a disk or folder mounted inside it (Linux and WSL) |
| 84 | 2.1.352 | moving a session to the background, with `←`, `/background` or the exit dialog, losing a conversation … |
| 85 | 2.1.352 | a background copy made with `claude --bg --resume <id>` losing its conversation when restarted before … |
| 86 | 2.1.352 | one very long message making every later message fail with "Prompt is too long" on Bedrock, Vertex, … |
| 87 | 2.1.352 | very long sessions' transcripts growing by gigabytes, and resuming slowly, because every compaction … |
| 98 | 2.1.352 | tool calls failing with a missing parameter behind gateways that send a call's whole input at once … |
| 100 | 2.1.352 | background subagents in the desktop app, VS Code, `claude -p` and the SDK not resuming, after their … |
| 101 | 2.1.352 | a subagent refusing to continue after Claude stopped it, because it was told you had rejected its command |
| 102 | 2.1.352 | programs started by a stopped subagent staying alive, and a subagent's result getting lost after another … |
| 103 | 2.1.352 | a stopped teammate still running its queued tool calls |
| 104 | 2.1.352 | sessions still showing as needing input after you answered Claude's question while a background agent … |
| 107 | 2.1.352 | wake-ups that Claude schedules for itself often running as a `/loop` that nobody started |
| 109 | 2.1.352 | plan mode asking you to approve a blank plan when Claude hadn't saved the plan to its file, and losing a … |
| 110 | 2.1.352 | a plan approved with "clear context" starting without Claude being told its working directory, model, … |
| 111 | 2.1.352 | the first turn after `/goal`, a `!` command or an MCP prompt starting without plan mode's instructions |
| 113 | 2.1.352 | the spinner and elapsed time freezing in fullscreen on macOS and Linux after a file edit or after … |
| 115 | 2.1.352 | letters going missing after some emoji, and background sessions redrawing the whole pane at every small … |
| 116 | 2.1.352 | an unknown-command error repeating in a loop after `source ~/.zshrc` or `source ~/.bashrc` when mise is … |
| 118 | 2.1.352 | built-in tool calls being refused when a `PreToolUse` hook in managed settings returned `updatedInput` … |
| 121 | 2.1.352 | `/reload-plugins` not restarting a plugin's local MCP server that had failed to start, and mouse clicks … |
| 123 | 2.1.352 | Claude repeating a connector's action, such as sending an email, when a new message from you cut it off |
| 124 | 2.1.352 | Claude still saving memories in a conversation resumed with auto-memory turned off by … |
| 125 | 2.1.352 | Claude not seeing why a command was flagged after you answer No to a dangerous `rm`, or to auto mode's … |
| 131 | 2.1.349 | auto mode and plan mode asking about ordinary shell commands when … |
| 132 | 2.1.349 | a resumed session sometimes running a command or edit again after Claude Code was killed or crashed in … |
| 134 | 2.1.349 | Claude replacing a long conversation with a summary on your return after you had turned idle compaction … |
| 143 | 2.1.349 | Ctrl+C at an idle prompt stopping background agents for good: Claude can now resume them when you ask, … |
| 145 | 2.1.349 | subagents being unable to stop the background agents they started |
| 146 | 2.1.349 | subagents mixing up facts between web pages that they fetched at the same time |
| 148 | 2.1.349 | a skill with `context: fork` sometimes returning "Skill execution completed" or "Command completed" … |
| 150 | 2.1.349 | `--fork-session` copies working on the original session's `/goal` while the original is still open; the … |
| 152 | 2.1.349 | MCP sign-in not asking for the scope that the server names, which could give a token that the server … |
| 153 | 2.1.349 | a plugin's `.mcpb` or `.dxt` MCP server failing to start when its manifest leaves out `args` |
| 155 | 2.1.349 | `claude plugin validate` not warning about marketplace entries whose `hooks` is a file path or array, … |
| 157 | 2.1.349 | `-p` and SDK sessions losing a tool call when a `PreToolUse` hook deferred several in one response; the … |
| 158 | 2.1.349 | `claude -p --resume` running a tool call that a hook had deferred but giving Claude an error instead of … |
| 163 | 2.1.349 | background sessions and agent view suggesting a restart that doesn't apply an update; they now name the … |
| 164 | 2.1.349 | OpenTelemetry `api_request` events missing for stopped and retried replies, billed auto mode checks, … |
| 165 | 2.1.349 | `cost_usd` on an OpenTelemetry `api_request` event including earlier tries; each try now has its own … |
| 168 | 2.1.348 | some HTTP MCP servers losing their tools after a short network loss |
| 170 | 2.1.348 | Claude restarting a background command, agent, monitor or MCP call that you had stopped, after the app … |
| 171 | 2.1.348 | the usage limit message repeating each time a background command, scheduled task, teammate or other … |
| 173 | 2.1.348 | Claude removing passwords and codes from auto memory after you had asked it to remember them, in … |
| 174 | 2.1.348 | auto mode blocking steps of a plan that you had just approved in the terminal, VS Code or Claude … |
| 175 | 2.1.348 | auto mode refusing Claude's first edit to common project files, such as `package.json`, just because … |
| 176 | 2.1.348 | auto mode refusing some Bash commands that delete nothing as dangerous removals |
| 177 | 2.1.348 | Claude waiting indefinitely when told to continue only after a background subagent completes |
| 178 | 2.1.348 | auto mode behind a gateway sending a message up to 13 times when the gateway refuses it with an … |
| 179 | 2.1.348 | a slow commit or push being moved to the background when a subagent reported back, where a failing … |
| 181 | 2.1.348 | a session resumed right after a compaction overwriting its earlier file backups, so that rewinding code … |
| 185 | 2.1.348 | a session rename or automatic title sometimes reverting to the old name, and background sessions being … |
| 186 | 2.1.348 | mouse movement interrupting Claude or typing text like `35;61;29M` into the prompt in fullscreen mode on … |
| 191 | 2.1.348 | a stray space being added to the prompt when a new line follows a pasted image |
| 192 | 2.1.348 | plugin marketplace updates deleting your own unpushed changes in the marketplace's folder; they now go … |
| 193 | 2.1.348 | automatic plugin updates replacing a working plugin with one whose npm packages couldn't be installed |
| 195 | 2.1.348 | custom agents, commands, and output styles in `~/.claude` disappearing from a running session when … |
| 196 | 2.1.348 | "No transcript found for agent ID" when Claude messages an earlier subagent after `/branch` or after … |
| 198 | 2.1.348 | subagents not getting the new folder's `CLAUDE.md` after a `/cd`, and `InstructionsLoaded` hooks not … |
| 201 | 2.1.348 | stopping a status line, hook, or shell command on macOS and Linux sometimes terminating an unrelated … |
| 202 | 2.1.348 | connectors sometimes having no tools when their server refused a setup message |
| 204 | 2.1.348 | forms from MCP servers: some were cancelled after a sign-in or reconnect, the first stayed open after … |
| 207 | 2.1.348 | OpenTelemetry export over gRPC with TLS to a collector set by IP address |
| 212 | 2.1.348 | `claude purge` silently leaving the transcripts of git worktrees outside the project folder; it now … |
| 214 | 2.1.348 | an unknown command starting shells until memory ran out on Fedora without `gettext` installed |
| 215 | 2.1.348 | links in Claude's replies not showing their address in screen reader mode |
| 216 | 2.1.348 | the folder trust prompt not showing the security guide's address in screen reader mode and in … |
| 217 | 2.1.348 | the timers on shell and agent pages in `/tasks` redrawing every second in screen reader mode |
| 218 | 2.1.348 | Ctrl+Backspace, Option+Delete and Ctrl+W not deleting a word in menu text fields in screen reader mode |
| 219 | 2.1.348 | screen magnifiers not following the selected row in `/diff` and other plugin panes. The cursor now moves … |
| 220 | 2.1.347 | Claude being told to carry on with its last task and ask you nothing after `/compact`, or when a … |
| 221 | 2.1.347 | auto mode ignoring what you say when it decides what to allow: to a running subagent, in the terminal … |
| 222 | 2.1.347 | `WebFetch` allow rules not covering pages that Claude reads through a subagent: auto mode reviewed each … |
| 223 | 2.1.347 | Claude Code telling you to run `/login` or sign in when a firewall, proxy or organization policy refuses … |
| 224 | 2.1.347 | Re-authenticate in `/mcp` signing you out of some servers; to revoke the old token, choose Clear … |
| 225 | 2.1.347 | MCP tools missing or out of date for a whole session when an HTTP server's first list of them is cut … |
| 226 | 2.1.347 | messages from a channel (`--channels`) being lost in the terminal when it sent them before Claude Code … |
| 227 | 2.1.347 | `claude --continue` in a worktree opening an old copy of a Claude Desktop conversation, and `/resume` … |
| 228 | 2.1.347 | `/rewind` leaving agents running that the removed messages had started, and not saying when a file has … |
| 229 | 2.1.347 | Claude overwriting saved memories that it hadn't read, or lines that another session had added to … |
| 231 | 2.1.347 | subagents restarting after you stop them if a late message arrives from the Claude app, and "Send now" … |
| 232 | 2.1.347 | subagents being unable to write `.md` files whose names start with report, summary, findings or analysis |
| 233 | 2.1.347 | subagents and tools being unable to open images that you send while Claude is working |
| 235 | 2.1.347 | plugins in your own `enabledPlugins` settings not loading when they weren't on your computer yet, and … |
| 237 | 2.1.347 | `SessionStart` hooks that append to `CLAUDE_ENV_FILE` adding the same lines at every resume and … |
| 238 | 2.1.347 | `SessionStart` hook messages not showing after `/clear`, plain text from `mcp_tool` hooks on a prompt … |
| 239 | 2.1.347 | typing freezing for seconds when a hook's `watchPaths` names a huge folder, or at startup when your … |
| 245 | 2.1.347 | plan mode in `claude -p` spending turns looking for a tool that isn't there before it gives the plan |
| 246 | 2.1.347 | `claude purge` saying that it deletes memory that it keeps, such as a worktree's; it now warns about … |
| 249 | 2.1.347 | path lists such as `@./`: Tab closed the list on Windows, and Enter or Tab could overwrite another word … |
| 250 | 2.1.347 | copied text in fullscreen mode holding extra lines from behind the `@` and `/` menus, or missing words … |
| 251 | 2.1.347 | narrow windows cutting off file names in `/memory` and the default model in `/model`, and hiding "don't … |
| 252 | 2.1.347 | screen reader mode: prompts in background sessions took only Esc, and VoiceOver skipped new text in … |
| 254 | 2.1.347 | failed commands being blamed on low inodes when the disk doesn't report how many are free |
| 255 | 2.1.347 | connection failures behind company certificates that limit the IP addresses they cover |
| 257 | 2.1.346 | Claude often ignoring your next message after you press Esc on `/compact` or a `!` command, or `/rewind` … |
| 258 | 2.1.346 | "Summarize from here" in `/rewind` losing part of the conversation when you pick a message that comes … |
| 259 | 2.1.346 | long conversations failing with "Prompt is too long" after a large `CLAUDE.md` changes, and summaries … |
| 260 | 2.1.346 | deleting a background session in `claude agents` also deleting a worktree that another session uses, … |
| 262 | 2.1.346 | subagents ending early, without a result, after they start a Monitor, and sometimes losing their task … |
| 263 | 2.1.346 | commands with a `timeout` over 10 minutes being stopped early in `claude -p`, the Agent SDK and cloud … |
| 266 | 2.1.346 | the `@` list attaching the wrong file, or none, for some names with non-English letters, symbols or … |
| 270 | 2.1.346 | built-in commands such as `/plan` and `/goal` running twice when a new message interrupts a … |
| 272 | 2.1.346 | skills with `context: fork` reporting only success when their agent hit `maxTurns`, or when … |
| 273 | 2.1.346 | Claude Code telling you to run `/login` when the API refuses a request for another reason, such as a … |
| 275 | 2.1.346 | Claude not seeing changes to an MCP server's tools until it reconnects, when the server doesn't declare … |
| 277 | 2.1.346 | Claude still starting workflows after you turn Ultracode off in a conversation that was compacted |
| 278 | 2.1.346 | `/code-review` of a branch in a shallow clone reporting changes that the branch never made |
| 282 | 2.1.346 | forking a `/btw` side question with `f` asking the question a second time |
| 284 | 2.1.346 | `claude agents` showing a resumed background session twice, and the error for an outdated session not … |
| 286 | 2.1.346 | copied text missing or repeating lines in fullscreen mode when you scroll or drag past the edge while … |
| 287 | 2.1.346 | the cursor jumping out of the prompt while you type when an MCP server's form is waiting |
| 291 | 2.1.346 | plugin marketplaces on Bitbucket failing over SSH on a computer that trusts only one of `bitbucket.org` … |
| 292 | 2.1.346 | the error for adding an Anthropic web address as a plugin marketplace, which now names the official … |
| 293 | 2.1.346 | Git over SSH failing in the sandbox despite `allowRead` on your key, when `~/.ssh` or its files are … |
| 295 | 2.1.345 | conversations staying stuck on "Prompt is too long" when your MCP tools are too large for one request |
| 296 | 2.1.345 | MCP servers being skipped for up to 15 minutes after you correct their settings, and long calls to local … |
| 297 | 2.1.345 | an unrelated program sometimes being ended when Claude Code stops a local MCP server, on macOS and Linux |
| 298 | 2.1.345 | plugins being uninstalled after a rename when their marketplace can't be read, and no longer loading … |
| 299 | 2.1.345 | `claude plugin install` failing for official plugins on a computer where you had never opened Claude Code |
| 300 | 2.1.345 | plugin marketplaces on Bitbucket failing over SSH after Bitbucket's move from bitbucket.org to … |
| 303 | 2.1.345 | resumed conversations behind an `ANTHROPIC_BASE_URL` gateway switching to another model ID, which could … |
| 304 | 2.1.345 | rewind overwriting your own changes to a file after Claude's edit to it was refused |
| 305 | 2.1.345 | pictures and documents being removed from the conversation without notice when the API refuses one |
| 306 | 2.1.345 | background hooks failing silently: you now see when one fails, and Claude gets the message of an `async` … |
| 307 | 2.1.345 | hooks in a project's settings getting the wrong `$CLAUDE_PROJECT_DIR` after `/cd`, and a CLAUDE.md that … |
| 309 | 2.1.345 | worktree sessions and subagents refusing ordinary Bash commands, such as loops and `source` |
| 310 | 2.1.345 | Bash commands of parallel subagents waiting, sometimes for minutes, in repositories where `git status` … |
| 311 | 2.1.345 | subagents in a scheduled task getting the whole task and sometimes doing all of it |
| 312 | 2.1.345 | subagents' worktrees staying locked after their background work ended, or being deleted when a message … |
| 313 | 2.1.345 | Claude waiting for background agents that had already finished, after you rewind, retry or edit a message |
| 314 | 2.1.345 | Stop and Esc not ending a command that the "Send now" button had moved to the background |
| 315 | 2.1.345 | `/stop` typed in `claude agents` starting a new session; it now tells you to open the session you mean … |
| 316 | 2.1.345 | long background sessions stalling on the first turn after a restart |
| 317 | 2.1.345 | `/code-review` asking for permission at every read when the branch or commit isn't checked out |
| 320 | 2.1.345 | Claude still saving memories in an open conversation after you turn auto-memory off |
| 321 | 2.1.345 | `claude purge` reporting success while leaving data behind when `~/.claude/projects`, or a project's … |
| 323 | 2.1.345 | small or narrow windows hiding the selected option in questions and `/model`, "don't ask again" in … |
| 324 | 2.1.345 | copied text being repeated or out of order when you scroll while selecting in fullscreen mode |
| 326 | 2.1.345 | sandboxed commands sometimes not starting on Linux when a folder they can't write to is inside one they … |
| 327 | 2.1.345 | `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` on Linux stopping Bash from loading `~/.profile` |
| 330 | 2.1.345 | OpenTelemetry's active time counting the time that a computer slept during a reply |
| 334 | 2.1.341 | remote MCP servers asking you to sign in again after several sessions used them at once, and your answer … |
| 335 | 2.1.341 | images sometimes being dropped from the conversation |
| 336 | 2.1.341 | compaction failing in conversations with many large images, and some turns that read many large files … |
| 337 | 2.1.341 | scheduled tasks sometimes running in several sessions at once, or not running in a background session … |
| 338 | 2.1.341 | background sessions sometimes repeating their first prompt or a tool call after a restart |
| 340 | 2.1.341 | auto mode denying some actions on models such as Sonnet 5.5 and Haiku 5.5; its notice about billed … |
| 342 | 2.1.341 | resumed sessions sometimes missing earlier messages in `claude -p`, and refusing edits to files that … |
| 345 | 2.1.341 | memory growing by a gigabyte or more when Claude edits large files many times in one turn, in the … |
| 348 | 2.1.341 | `claude doctor`, `claude update`, `/status` and plugin installs hanging for up to 10 minutes when npm or … |
| 349 | 2.1.341 | freezes when you expand a very large diff, import another agent's settings with thousands of MCP … |
| 350 | 2.1.341 | finished subagents not getting your messages after you move a session to the background |
| 351 | 2.1.341 | the agents view forgetting your `/model`, `/effort` and `/fast` choices for new sessions after an update |
| 362 | 2.1.341 | the terminal being left unusable when `claude attach` is killed, and the keyboard staying stuck after … |
| 363 | 2.1.341 | words like "down" or "escape" acting as keys in menus and questions when you type quickly or dictate |
| 364 | 2.1.341 | fullscreen mode sometimes not copying the text you selected, and not following new output after you … |
| 365 | 2.1.341 | missing items in very long lists, tables inside lists showing as plain text, and Hindi, Bengali and … |

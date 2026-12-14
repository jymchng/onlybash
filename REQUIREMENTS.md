# Requirements

Every requirement the project owner has stated, collected from the working
sessions (2026-12-10 → 2026-12-11). Status: ✅ done · 🚧 in progress · ⏳ queued.
Newest additions are at the end of each section.

## Product

| # | Requirement | Status |
| --- | --- | --- |
| P1 | Implement the PRD in `extracted/` (minimal-harness paper summary, Agent API synthesis, distributed agent session fabric) fully: Agent API, model-first runtime, session fabric. | ✅ |
| P2 | The minimal-harness philosophy is the product: no prescribed workflow in the runtime; limits live in budgets, sandboxes and approvals. | ✅ (standing rule) |
| P3 | The agent can create subagents (`task` tool, delegation with a depth cap and concurrency). | ✅ |
| P4 | Wire real OpenAI and Anthropic provider APIs (plus settings-driven providers, ChatGPT sign-in, `/model`). | ✅ |
| P5 | Rename the project from EVRA to OnlyBash (binary `onlybash`). | ✅ |
| P6 | Max output tokens 128,000, configurable like Claude Code (`maxOutputTokens` / `ONLYBASH_MAX_OUTPUT_TOKENS`). | ✅ |
| P7 | Prompt caching like Claude Code, for every provider (`cache_control` etc.). | ✅ |
| P8 | Conversation compaction: `/compact` and `/autocompact`. | ✅ |
| P9 | Skills and MCP servers, studied from Claude Code and configured the same way (`SKILL.md`, `.mcp.json`, `mcpServers`, scopes, approval). | ✅ v0.8.22 |
| P10 | Claude Code's ask-user tool (AskUserQuestion) in OnlyBash. | ✅ |
| P12 | A `send_message` tool, as Claude Code's SendMessage: the agent messages its own subagents and other sessions on this machine (now); remote sessions later. | ✅ (send_message: own subagents, parent, other sessions on this machine; remote sessions remain future work; evidence/63) |
| P22 | Fix SendMessage routing found while proving it: a session id must reach that session; `task` must not accept a session id as `agent_id`; a background agent's notice must not split a tool row from its result. | ✅ (evidence/66, 68) |
| P23 | Settings identical to Claude Code's `settings.json` (same keys and meaning) with complete parity for its environment variables; docs on adding providers to `~/.onlybash/settings.json`; `discoverModels: true` lists the models from `<baseUrl>/models`; OnlyBash must never hardcode model details. | ✅ every Claude Code key loads (unused ones listed by `onlybash config`); `permissions` rules/defaultMode/dontAsk enforced; 48 of Claude Code's 418 env vars mapped, the rest explained (`onlybash config env --all`, docs/env-vars.md); no model names/prices in the binary; docs/configuration.md "Add a provider"; evidence/69–72 |
| P24 | `onlybash config init` creates `~/.onlybash/settings.json` only if it is absent: the essential settings with good defaults and, above all, worked examples of adding custom providers with `discoverModels: true` (models from `<baseUrl>/models`). | ✅ `internal/config/defaults/settings-init.json`, never overwrites (O_EXCL, 0600); evidence/69, 73 |
| P13 | The harness's tool set, as Claude Code's: Skills, MCPs, Bash (background and foreground), Subagent / Agent, AskUserQuestion, SendMessage, **WebSearch**, **WebFetch** (implement the missing ones). | ✅ (all present; SendMessage P12) |
| P14 | Claude Code's permission modes, cycled with shift+tab: auto mode on, bypass permissions on, manual mode on, accept edits on, plan mode on. | ✅ (bypass only with `--dangerously-skip-permissions`; evidence/64, 65) |
| P15 | Slash commands: /autocompact, /compact, /model, /status, /clear, /exit, /skills, /mcp, /usage, /goal (add `/exit`). | ✅ (all in `internal/tui/slash.go`) |
| P16 | Use Claude Code's system prompt, tool descriptions and prompts. Done as prompts *modelled on* Claude Code's (same structure, guidance and tool contracts) in original wording: Anthropic's prompt text is not copied verbatim into this public repository. | ✅ system prompt in Claude Code's sections, permission mode and environment stated, one-line tool list; every tool and parameter described (`docs/prompts.md`, evidence/95) |
| P17 | Subagents run in parallel: several Agent calls in one turn run at once, and the agent can background a subagent (Claude Code's run_in_background), so spawning never blocks the turn. | ✅ (v0.8.30: parallel task calls, run_in_background, answers delivered as task notifications; evidence/56–60) |
| P19 | Agents work in the user's project directory (the TUI's folder), not an empty session workspace, so "study this repository" sees the repository. | ✅ (runs work in the TUI\'s folder; state stays in the session folder; evidence/61) |
| P18 | Subagents can run in their own git worktrees (Claude Code's `isolation: "worktree"`), so parallel agents do not trample each other's changes. | ✅ (each subagent gets a git worktree on branch onlybash/agent-…; unchanged ones removed; evidence/62) |
| D5 | Document how WebSearch (and WebFetch) are implemented. | ✅ (`docs/web-tools.md`) |
| P20 | Agent memory like Claude Code's: project/user memory files (ONLYBASH.md / CLAUDE.md / AGENTS.md) loaded into the prompt, /memory to view and edit them, and auto memory the agent keeps across sessions. | ✅ (project-scoped `MEMORY.md`, `auto_memory`, `/memory`; verified in Go tests and tmux) |
| T24 | /background (same as ←: send the running turn to the background), /rename (rename the session), /export (save the conversation as .txt), studied from Claude Code. | ✅ studied in Claude Code 2.1.346 (`research/claude-code-agent-ux/screenshots/rename-export.txt`); evidence/96, 97 |
| P21 | Claude Code's logic is ported, not only its look: each permission mode enforces what Claude Code's does (manual asks before edits and commands, accept edits auto-approves file edits, plan is read-only until the plan is approved, auto approves safe actions, bypass never asks). | ✅ (runtime `permit()`, permission prompt, `exit_plan_mode`; evidence/64, 65) |
| P11 | Claude Code's `/goal` in OnlyBash. | ✅ |
| P25 | Test OnlyBash memory in tmux. | ✅ |
| P26 | Study Claude Code's `/memory` in tmux with `http://localhost:4000` and `gpt-6-luna`. | ✅ |
| P27 | Verify Claude Code can return a model response through `http://localhost:4000` with `gpt-6-luna`. | ✅ 2026-12-12: "say hello in one word" → "Hello." (`research/claude-code-agent-ux/screenshots/rename-export.txt`) |

## Terminal UI

| # | Requirement | Status |
| --- | --- | --- |
| T1 | The TUI looks and feels like Claude Code: study the real app (`claude` in tmux, via localhost:4000 / gpt-6-luna; unbundling allowed); do not guess. | ✅ (standing rule) |
| T2 | Study and reproduce the animations (spinner, verbs, tips). | ✅ |
| T3 | Record all findings (`research/claude-code-agent-ux/`). | ✅ (standing rule) |
| T4 | The input cursor must be visible. | ✅ |
| T5 | Tool-call rendering like Claude Code (not "ugly"). | ✅ |
| T6 | `@mentions` (agents and files). | ✅ |
| T7 | The footer lists subagents; clicking one opens its transcript. `←` reaches the agent hub. | ✅ |
| T8 | The TUI opens the alternate screen. | ✅ |
| T9 | Interface text in formal title case ("Beautify, title case, formal"). | ✅ |
| T10 | Subagent UX aligned with Claude Code (agent panel, agent view, hub, notices). | ✅ |
| T11 | Remove `/subagents`, `/agents`, `/sessions`, `/tasks`, `/watch`, `/mode`. | ✅ |
| T12 | `/autocompact` overlay (slider), studied from Claude Code. | ✅ |
| T13 | UI follows standards: Bash rows show the clipped command, real output, and Claude Code's turn summary ("listed 1 directory, ran 3 shell commands"). | ✅ v0.8.21 |
| T14 | `! <bash command>` shell mode. | ✅ v0.8.21 |
| T15 | Agent rows are event-driven: the session emits events, the TUI ingests and renders them (`● Agent(…)` → `Done (N tool uses · Xk tokens · Ns)`). | ✅ v0.8.21 |
| T16 | `/skills` behaves like Claude Code's (not a dump of every skill). | ✅ |
| T17 | The subagent transcript view looks exactly like the main (foreground) conversation. | ✅ |
| T19 | The start-up banner is the block-letter ONLYBASH logo with the tagline "── THE BASH-POWERED WORKSPACE ──". | ✅ |
| T20 | Tool-call blocks are not cramped: one blank line between every `●` block (tool rows, agent rows, answers), as Claude Code, enforced by the layout rather than by each renderer. | ✅ |
| T21 | Agents hub: ctrl+r renames a session; Space gives an immediate reply. Study Claude Code and align. | ✅ |
| T22 | `/goal`, `/usage`, `/status` and `/mcp` behave as Claude Code's (studied in tmux first). | ✅ |
| T23 | No `ctx 0%` (or cost) in the footer; the TUI may change anything to look like Claude Code. | ✅ |
| T18 | `Bash(…)` can run in the background: the user presses ctrl+b, or the agent spawns it in the background; the footer shows `· <N> background tasks · ↓ to manage` (or `<P> shell(s)`) while any run, and agent rows show `waiting on 1 shell`. Study Claude Code and emulate it exactly. | ✅ |
| T25 | Adapt Claude Code’s memory panel controls and file selection to OnlyBash. | ✅ |

## Documentation

| # | Requirement | Status |
| --- | --- | --- |
| D1 | `docs/`, `AGENTS.md`, `CLAUDE.md`, `LICENSE`, `README.md`, `CHANGELOG.md`. | ✅ |
| D2 | Write down the minimal features in the docs. | ✅ |
| D3 | A document of every tool OnlyBash has and every command. | ✅ `docs/reference.md` |
| D4 | Note all requirements in `REQUIREMENTS.md` (this file). | ✅ |

## Process

| # | Requirement | Status |
| --- | --- | --- |
| R1 | GitHub repository public under `jymchng`; delete the zip once unzipped. | ✅ |
| R2 | Branch strategy: work on branches (subagents in their own worktrees), commit and push regularly, merge into `dev`, then `main`; the full CI runs on `main`; when it passes a `vA.B.C` tag is cut, and the tag's release CI publishes the binaries on GitHub. | ✅ (standing rule) |
| R3 | Bump the **patch** version for releases. | ✅ (standing rule) |
| R4 | Do not run the full test suite locally (machine overloaded): targeted tests locally, CI runs everything. | ✅ (standing rule) |
| R5 | At most one subagent at a time; do the work directly. | ✅ (standing rule) |
| R6 | Never commit the `.txt` session transcripts; commit everything else. | ✅ (standing rule) |
| R7 | Cut a new release after changes; install the build locally when asked. | ✅ (standing rule) |
| R8 | Evidence (screenshots via tmux, e.g. building a FastAPI URL shortener in a tmp directory) goes in `evidence/`. | ✅ |
| R10 | Test that every OnlyBash command works (CLI subcommands, TUI slash commands), with evidence. | ✅ CLI (`scripts/cli-smoke.sh`, 57/57, evidence/67, 73); every TUI slash command in tmux (evidence/98) |
| R9 | Save all screenshots: every tmux capture taken while studying Claude Code (`research/claude-code-agent-ux/screenshots/`) or verifying OnlyBash (`evidence/`) is kept in the repository. | ✅ (standing rule) |
| R11 | Always save progress in `PROGRESS.md` and the owner's instructions in `REQUIREMENTS.md`; state this rule in `CLAUDE.md` and `AGENTS.md`. | ✅ rule in both files; P23/P24 progress saved in `PROGRESS.md` |
| R12 | Merge the memory changes into dev and then main following AGENTS.md. | ✅ |

## Conversation controls

| # | Requirement | Status |
|---|---|---|
| P28 | Continue and resume conversations like Claude Code. | ✅ |
| P29 | Study and implement mid-turn message and command queuing and Ctrl+X Ctrl+S immediate sending. | ✅ |
| P30 | Implement the onlybash agents entry point. | ✅ |
| P31 | Use the authenticated OnlyBash TUI in tmux in /root/python_projects/agt to delegate a repository study and produce a report. | ✅ (subagents inspected; quota interrupted model synthesis; Codex finished report) |
| P32 | Keep the OnlyBash input cursor steady. | ✅ |
| P33 | Open the selected agents hub session with either Enter or Right. | ✅ |
| P34 | Study Claude Code agents hub interaction in tmux and match its keyboard behavior, including double Ctrl+C. | ✅ |
| P35 | Match goal confirmation spacing and wrapping, and show the goal state and resume action after model failures. | ✅ |
| P36 | Complete parity with Claude Code TUI animations, behavior, CLI commands and arguments. | ✅ every Claude Code 2.1.346 CLI flag/command and slash command with a local meaning is implemented (v0.8.53 onward); animation timing matched (`evidence/121`); the rest are tied to Anthropic accounts, cloud, plugins, hooks or skills (listed in PROGRESS) |
| P37 | Enhance the README and documentation for everyday CLI and terminal use. | ✅ |
| P38 | Update Codex model selection in OnlyBash. | ✅ |
| P39 | Remember the last /model selection for new conversations. | ✅ |
| P40 | Wrap up the background-session work, record a handover in PROGRESS.md, and publish the next patch release. | ✅ |
| P41 | (2026-12-12) Form the system prompt, the prompts, and the tool and tool-parameter descriptions (P16 first). | ✅ `internal/runtime/prompt_text.go`, `descriptions.go`; `docs/prompts.md`; evidence/95 |
| P42 | (2026-12-12) Write an ANSWERS.md recording every question and its answer; add the rule to AGENTS.md and CLAUDE.md. | ✅ ANSWERS.md, AGENTS.md, CLAUDE.md |
| P43 | (2026-12-12) Merge PR #1 (website and documentation). | ✅ merged into dev as `2ee9246` |
| P44 | (2026-12-12) Study the previous session transcript (`onlybash-2243-12-12-2026.txt`) and test OnlyBash live with `localhost:4000` / `gpt-6-luna`. | ✅ `evidence/122-live-gpt-6-luna.txt`; two bugs found and fixed (print-mode stdin hang, hub-session follow-up not shown) |
| P45 | (2026-12-12) Verify the subagent screen displays the transcript exactly as the foreground agent displays it. | ✅ verified byte for byte with ANSI after fixing three gaps (`evidence/123-subagent-view-matches-main.txt`) |
| P46 | (2026-12-12) Make it robust: whenever the main transcript UI/UX changes, the subagent transcript changes with it (one rendering path, not a copy). | ✅ replay through main's own code + `TestAgentViewMatchesMain` (`evidence/124-agent-view-replay.txt`) |
| P47 | (2026-12-12) Fix `"auth": "none"` for Anthropic-style providers, and make "no model provider configured" say why. | ✅ `ProviderConfig.KeyOptional`; `noProvider()` names the cause; tests `TestAnthropicKeyOptional`, `TestKeylessProviderIsKeyOptional`, `TestNoProviderNamesCause`; live `-p` → "Hello" via localhost:4000 with `auth none` (evidence/125) |
| P48 | (2026-12-12) Study how OnlyBash can make configuration management easier (`onlybash config set …`, good guides in docs/, `onlybash config init` writing a detailed example `~/.onlybash/settings.json`) and implement it. | ✅ `config add-provider`, `config get`, `--project/--local`, `config check`, validation in `config set`, restart hint, `config init` → settings.example.json, docs/config-guide.md; tests `TestCLIConfig*`; live evidence/125 |
| P49 | (2026-12-12) Study how sessions of different providers are managed, so an Anthropic session can be resumed while the user is also signed in with ChatGPT OAuth. | ✅ found: agents record provider+model, so resume already used the session's provider, but every session was lost on daemon restart (404) — fixed with `store.OpenMemoryFile` (`~/.onlybash/daemon/state.json`); env-only providers get an explanatory error; docs/config-guide.md#several-providers; tests `TestMemoryFile*`, `TestOtherProviderHint`; live: gw session resumed after switching to chatgpt + restart → "PELICAN" (evidence/126) |
| P50 | (2026-12-12) Note down the answers in a guide; also note them in `ANSWERS.md`, and add this as a rule in `AGENTS.md` and `CLAUDE.md`. | ✅ `docs/guides/questions-answered.md` (localhost:4000, config management, resuming across providers, restarts, subagent view); ANSWERS.md entries; rule in AGENTS.md and CLAUDE.md; linked from README and config-guide |
| P51 | (2026-12-12) Take the website's new guides and my own guides and merge them to main. | ✅ dev → main `46fe4a6` (website guides from PR #2/#3, `docs/guides/questions-answered.md`, AGENTS/CLAUDE rule); website `tsc --noEmit` clean; CI green; released v0.8.62 |
| P52 | (2026-12-12) Website `providers.json`: generate it in `npm run build` if it can be generated, else copy it; then merge dev into main (to publish the website ASAP). Also: remove `internal/config/defaults/providers.json` if no longer used. | ✅ generated by `website/scripts/sync-providers.mjs` (prebuild/predev/pretypecheck) from `internal/config/defaults/providers.json`, which is kept: the binary embeds it (`internal/config/settings.go`); `npm run build` clean; main `0f68115`, CI green, v0.8.63 |
| P53 | (2026-12-12) Fix the UI during a live run (`/effort` typed during a `/goal` turn shown as a queued prompt with no answer; queued prompts glued to the agent block; footer cut to `← f…`). Also: when the cursor moves down to the agent list, the cursor should disappear from the input bar. | ✅ immediate commands, queued block spacing, footer drops the cycle hint first, input blurred while the panel/shell list has focus; tests `TestImmediateCommandsWhileRunning`, `TestQueuedBlockSpacing`, `TestFooterDropsCycleHintFirst`, `TestInputCursorHiddenWhilePanelFocused` (mutation-checked); live evidence/127 |
| P54 | (2026-12-12) Make `Agent(...)` always backgrounded. | ✅ `task` tool always dispatches in the background; print mode (`await_background_agents`) and subagents wait for their agents; `/goal` holds its check while agents work; tests `TestDelegation`, `TestParallelSubagents`, `TestRunAwaitsBackgroundAgents`, `TestGoalWaitsForBackgroundAgents`; live: `-p` returns the subagent's count, a `/goal` with 2 subagents keeps the prompt free (evidence/128). Open item fixed in P56 |
| P55 | (2026-12-12) The conversation is unscrollable; fix it. | ✅ mouse wheel and PgUp/PgDn scroll (alt screen + mouse capture had disabled terminal scrollback), clamped at top/bottom, view anchored while output arrives; `TestConversationScrolls`; live evidence/128 |
| P56 | (2026-12-12) Fix it (a subagent's permission request waits in an approval queue nobody sees, so it hangs). | ✅ subagents of interactive tasks get `PermissionAsk` (`prompt_user`): their prompts open in the TUI titled `@agent`; tasks from the onlybash client and their children skip the approval queue (`no_approval_queue`), so `-p` refuses with the reason instead of hanging (main hung too before); tests `TestSubagentPermissionPrompts` (mutation-checked), `TestDelegatorChildPromptsUser`, `TestNoApprovalQueue`, `TestSubagentPermissionPromptShown`; live evidence/129 |
| P57 | (2026-12-12) Agent text between tool calls "simply fixed there and not move up with the conversation" (`…the living matrix.I found a focused CLI gap…`). | ✅ TUI commits streamed text to the transcript at each `tool.start` and `turn.start` (`flushAnswer`), so it sits above the next call and scrolls up; scrolled-up indicator; new turn resets scroll; live evidence/130 |
| P58 | (2026-12-12) Remove Read and Edit from the toolset the agent is exposed to (keep the code; the agent should not know they exist). Then: list all tools and ask whether to keep them — owner chose to remove `write` too, keep the rest. | ✅ `runtime.Options.FileTools` (off) gates `read`, `write`, `edit`; bash description and system prompt rewritten to do file work with bash; `TestFileToolsHiddenFromModel`; docs (README, prompts, reference, IMPLEMENTATION, api); live: the model lists `bash, transcript, auto_memory, task, send_message, web_fetch, web_search, shell_output, kill_shell` and edits/creates files with bash (evidence/130) |
| P59 | (2026-12-13) When navigating to `<N> shell[s]` on the footer the cursor disappears (correct) but `<N> shell[s]` is not highlighted; fix it. | ✅ focused count drawn bold reverse video (`footerRest`); test `TestFooterHighlightsFocusedShells`; live via localhost:4000 (`evidence/131-footer-shell-focus.ansi`: `ESC[1;7m1 shell`) |
| P60 | (2026-12-13) Follow Claude Code's UI: add `bypass permissions on`, which makes no permission required. | ✅ bypass in the shift+tab cycle by default unless `disableBypassPermissionsMode` disables it; `/permissions` names the cycle; tests `TestPermissionsCommand*`; live: cycled to bypass, `rm -rf junk && curl …` ran with no prompt (`evidence/132-bypass-permissions-live.txt`) |
| P61 | (2026-12-13) Change `■ interrupted` to `■ Interrupted, what should the Agent do?`. | ✅ test `TestInterruptAsksWhatNext`; live esc during `sleep 60` (`evidence/133-interrupted-what-next.txt`) |
| P62 | (2026-12-13) ctrl+x twice in the agents hub must delete the session completely; 4 sessions don't get deleted. | ✅ `DELETE /v1/sessions/{id}` + `Store.PurgeSession` (memory, postgres); hub calls it on the second ctrl+x for any state; tests `TestDeleteSessionPurges`, `TestDeleteSessionWithoutRecord`, `TestHubCtrlXTwiceDeletesSession`; live: 3 sessions deleted, gone after `onlybash restart` (`evidence/134-*`) |
| P63 | (2026-12-13) In the agents hub with the reply box open, the cursor at the original input bar must be gone. | ✅ hub input drawn without a cursor while replying or renaming; test `TestHubReplyHidesInputCursor` (fails without the fix); live via localhost:4000 (`evidence/135-hub-reply-one-cursor.{txt,ansi}`) |
| P64 | (2026-12-13) Consolidate all the tool calls. | ✅ consecutive calls fold into one group row (`tool_groups.go`), ctrl+o expands; tests `TestToolGroupsFoldRuns`, `TestCtrlOViewsNewerAgent`, `TestShellResultBlock`; live via localhost:4000 (`evidence/139-tool-group-{folded,expanded}.txt`) |
| P65 | (2026-12-13) Maintain a CHANGELOG.md. | ✅ one section per release rebuilt from tags (178 entries, 59 releases, no line lost); `scripts/changelog-cut.sh`; CI release notes from the section; rule in AGENTS.md/CONTRIBUTING.md |
| P66 | (2026-12-13) Queued messages must be sent at tool boundary. | ✅ session inbox (`runtime/inbox.go`), `POST /v1/sessions/{id}/messages`, `user.message`; TUI posts prompts typed mid-turn; tests `TestInboxAtToolBoundary`, `TestInboxKeepsTurnGoing`, `TestPostMessage`, `TestQueuedPromptGoesToRunningTurn`, `TestUnreadPromptsReturnWhenTurnEnds`; live via localhost:4000 (`evidence/136-*`) |
| P67 | (2026-12-13) Durations `4m58s` → `4m 58s`. | ✅ `shortDuration`; test `TestShortDurationSpacesUnits` |
| P68 | (2026-12-13) Pressing up on the input panel must show the user input history. | ✅ `input_history.go` (per-project `~/.onlybash/history.jsonl`, ↑/↓ with draft); test `TestUpRecallsInputHistory`; live (`evidence/138-*`) |
| P70 | (2026-12-13) In `onlybash agents`, opening a session showed 2 agents in the footer (`◯ main`, `● onlybash-cli`); clicking `main` was a completely new session. Clicking a session should only open that session, as Claude Code. | ✅ `panelRows` lists no `main` and no viewed-session row under `AgentHub`; esc returns to the hub; origin `› Session <id>`; test `TestAgentsCommandOpensOnlyTheSession`; live (`evidence/140-agents-open-session.txt`) |
| P71 | (2026-12-13) `/goal` when the goal is active doesn't work. | ✅ Reproduced: in another terminal (`onlybash agents` → session) `/goal` said "No goal set" for an active goal (`evidence/141-goal-before-no-goal-set.txt`). Goal stored on the session (`PUT`/`PATCH`/`DELETE /v1/sessions/{id}/goal`); every terminal shows and can clear it, the driver stops when cleared; hub sessions drive their own goal; `/goal …` acts at once during a turn. Tests `TestSessionGoalPutGetDelete`, `TestGoalIsSharedAcrossTerminals`, `TestProgressUpdateDoesNotRecreateClearedGoal`, `TestGoalProgressWaitsForStore`, `TestHubSessionDrivesItsGoal`, `TestAttachLeavesAnotherTerminalsGoal`, `TestGoalClearDuringTurnActsAtOnce`; live (`evidence/141-*`) |
| P72 | (2026-12-13) `/permissions` is NOT working. | ✅ Claude Code's `/permissions` is an interactive dialog (captured: `research/claude-code-agent-ux/screenshots/cc-permissions-dialog.txt`); OnlyBash printed a static summary. Now the dialog (`permissions_sheet.go`): tabs, search, add rule + where to save, delete with confirm, Workspace dirs, Recently blocked; transcript summary on close. Also fixed: commands with the menu closed (`/permissions `, esc) went to the model. Tests `TestPermissionsOpensDialog`, `TestPermissionsAddAndDeleteRule`, `TestPermissionsSearchAndFlagRules`, `TestPermissionsWorkspaceAndBlocked`, `TestDeniedToolCallIsRecentlyBlocked`, `TestSlashCommandWithMenuClosedRuns`, `TestRuleDescription`; live (`evidence/142-permissions-dialog-live.txt`) |
| P69 | (found 2026-12-13 while testing P66) Words typed in one burst that are key names (`end`, `up`, `enter`) were lost. | ✅ runes fed one at a time; test `TestRuneBurstIsTyped`; live (`evidence/137-rune-burst-typed.txt`) |
| P73 | (2026-12-13) Compaction notices must not be indented — "no tool call renders must be indented; indentation is reserved for outputs from that tool call", verified with tmux. | ✅ `commands.go`, `render.go`, `app.go`: `✻ Compacting conversation…` / `✻ Conversation compacted · …` start at column 0, like the turn summary; `TestCompactionRowsAreNotIndented`. |
| P74 | (2026-12-13) Make error messages truncated but still expandable with `ctrl+o`, as in Claude Code (studied live against `localhost:4000` / `gpt-6-luna`). | ✅ `errorLine`/`renderError`/`toggleFoldedError` in `internal/tui/app.go`: errors start at column 0 with `✗ `, wrap with a hanging indent, fold past 10 rows to `…` + `  (ctrl+o to expand)`, and `ctrl+o` expands (and refolds) the newest folded error in place, taking precedence over the tool-group and agent targets; provider error body bound 512 B → 8 kB (`internal/model/anthropic.go`); `TestLongErrorFolds`, `TestCtrlOTogglesFoldedError`, `TestShortErrorNotFolded`; live `evidence/143`. |
| P75 | (2026-12-13, issue #35) Add a `TodoWrite`-style todo tool, model-visible, with progress rendered in the TUI. | ✅ `todo_write` (`internal/runtime/tools_todo.go`): 1–100 items, status enum, `activeForm` required for the in-progress one, at most one in progress; full list saved to `memory/todo.json` (working memory, not operational state) and emitted as `todo.updated`; carried into the next turn's `## Task list` prompt section; TUI checklist above the composer (`Todos (N/M)`, `■`/`▸`/`□`, `… +N more` past six) and `· N/M todos` in the turn summary; `TodoWrite` name maps for permission rules; docs (`reference.md`, `api.md` events, `tui.md`); tests `TestTodoWrite*`, `TestTodoToolRegistered`, `TestTodosCarryAcrossRuns`, `TestTodoRows`, `TestTodoEventUpdatesModelInPlace`; live `evidence/144` |
| P76 | (2026-12-13, issue #54) MCP: browser-based OAuth for remote servers (GitHub, Linear, …) and legacy SSE transport support. | ✅ Legacy HTTP+SSE transport (`internal/mcp/transport_sse.go`, `TestLegacySSEServer`). OAuth 2.1 + PKCE (`internal/mcp/oauth.go`): RFC 9728 + RFC 8414 discovery, dynamic client registration (or `auth.clientId`), loopback redirect, code exchange, token in `~/.onlybash/mcp-auth.json` (0600, per server), silent refresh, `ErrSignInAgain` on a rejected refresh. Config `"auth": "oauth"` (+ optional `"oauth": {clientId, scopes, authorizeUrl, tokenUrl, registrationUrl}`). `onlybash mcp login NAME` and `login --paste NAME` (headless: prints the URL, takes back the redirect); `mcp logout NAME`; `/mcp` shows `oauth`/`sign-in required` and offers Sign in / Sign out; tokens never printed. Tests `TestLegacySSEServer`, `TestOAuthFlowExchangesAndStores`, `TestOAuthRefresh`, `TestOAuthServerConnects`, `TestHeadlessLoginPaste`, `TestMCPLogoutAndLoginUsage`; live `evidence/145`. |
| P77 | (2026-12-14) Do not impose any budget on a subagent (tokens, turns, no timeout); and a user must be able to message a subagent mid-turn — all transcript/conversation behaviour identical whether foreground agent or subagent. | ✅ Subagents run `Unlimited` (`max_tokens/max_budget/max_runtime/max_turns` = 0): `childExecution` no longer halves-and-floors, `effectiveExecution` clears defaults for an `Unlimited` task, the meter/`Resources.Remaining`/`writeBudget` treat 0 as unlimited (no negative remainder). Typing while viewing a live subagent posts to its running turn (`POST /v1/sessions/{id}/messages`, read at the next tool boundary) via `postToAgentTurn`, falling back to a follow-up on 409. Tests `TestUnlimitedExecutionNoBudget`, `TestEffectiveExecutionUnlimited`, `TestPromptUnlimitedBudget`, `TestTypingToLiveSubagentPostsToTurn`, `TestTypingToEndingSubagentFallsBack`; live `evidence/146`. |
| P78 | (2026-12-14) A message to a subagent is delivered but the "queued" UI does not show; show parity between the foreground agent and the subagent (identical transcript/conversation UI). | ✅ The agent view now draws a prompt posted to a still-running subagent with main's exact queued block (`❯ …` / `⎿  Queued · ctrl+x ctrl+s to send now`), clearing when the child reads it at its tool boundary (`agent_pending.go`: `addAgentPending`, `clearAgentPending`, `renderAgentPending`; `agentPostedMsg`; cleared from the child's `user.message` events in `agentViewMsg`). Tests `TestAgentPendingShowsThenClears`, `TestAgentViewBodyShowsPending`, and the queued assertion in `TestTypingToLiveSubagentPostsToTurn`; live `evidence/147`. |
| P79 | (2026-12-14) "REMOVE ALL WHAT SO EVER FUCKING LIMITS AND BUDGET" — even the main agent has a budget (a run died "budget exceeded: tokens 2112695/2000000"). | ✅ `core.DefaultExecutionConfig` leaves tokens, cost, turns and wall time unlimited (0 = unlimited across the meter, loop deadline and budgetBreach); only the per-tool result cap (64 KiB) stays. `memoryPromptLimit` falls back to the memory cap for unlimited runs so memory files still load. Caps remain opt-in (`--max-turns`, `--max-budget-usd`, execution limits in settings). Updated `TestDefaultExecutionConfig`, `TestLoadDefaults`, `TestPrintBudgetPreservesAgentLimits`; live `evidence/148` (a main turn's execution is all 0). |
| P80 | (2026-12-14) A backgrounded session reopened from the in-chat agents hub shows `› From main` and a `main` footer row, unlike Claude Code (a hub session is its own conversation). | ✅ Hub-opened sessions are marked (`subagentEntry.HubSession`); `agentViewBody` shows `› Session <id>` and `panelRows` omits the `main` row and the session row, matching the `onlybash agents` path (P70). A delegated subagent still shows `› From main`. `TestChatHubSessionOpensAsOwnConversation`, `TestPanelSubagentStillFromMain`. |

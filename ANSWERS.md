# Answers

Every question the project owner asks, with the answer given. Newest last.
Rule: see `AGENTS.md` ("Record every question and answer in `ANSWERS.md`").

## 2026-12-12 — "you mean localhost:4000 didnt answer previously."

Yes. Earlier the gateway at `localhost:4000` returned HTTP 429 (rate
limited), so the P27 live check could not run. On 2026-12-12 a hello-world
request through it succeeded, so P27 was marked done and the live
subagent-waiting check was run through it (`evidence/100`).

## 2026-12-12 — "does each onlybash session manages its own socket?"

No. One daemon per user (per `ONLYBASH_HOME`) listens on a random loopback
TCP port; its URL is in `~/.onlybash/daemon.lock` and requests carry the
bearer token in `~/.onlybash/control.key`. Every session is a record inside
that daemon, and all TUIs and CLI commands talk to it over HTTP/SSE.
Different `ONLYBASH_HOME` values get separate daemons. With the in-memory
store the session list is lost when the daemon restarts unless a persistent
store is configured.

## 2026-12-12 — "which means if there are many onlybash sessions then there will be a choked point?"

Partly. The daemon has no global cap on concurrent tasks, and each session's
turns run as separate goroutines, so the daemon itself is rarely the
bottleneck. The real limits are the model provider's rate limits (the 429s
from `localhost:4000`), the machine's CPU and RAM (shells, subagents, MCP
servers), and the single process: if the daemon dies, every session's
running turn stops. A configurable concurrent-task limit with a queue was
offered as a follow-up; it has not been requested.

## 2026-12-12 — "what slash commands, tools do onlybash has now"

Slash commands (dev after `/keybindings`): `/help`, `/model`, `/effort`,
`/compact`, `/autocompact`, `/context`, `/usage` (`/cost`), `/goal`,
`/status`, `/config`, `/permissions` (`/allowed-tools`), `/add-dir`, `/mcp`,
`/memory`, `/skills`, `/init`, `/clear`, `/rename`, `/export`, `/copy [n]`,
`/btw`, `/recap`, `/diff`, `/rewind` (`/checkpoint`, `/undo`), `/resume`
(`/continue`), `/branch` (`/fork`), `/background` (`/bg`), `/theme`,
`/statusline`, `/keybindings`, `/exit` (`/quit`); user-invocable skills appear
in the same menu.

Tools: `bash`, `shell_output`, `kill_shell`, `read`, `write`, `edit`,
`transcript`, `auto_memory`, `task`, `send_message`, `ask_user_question` and
`exit_plan_mode` (only when someone is watching), `skill`, `web_search`,
`web_fetch`, `finish` (guided mode), `structured_output` (`--json-schema`
only), and `mcp__<server>__<tool>` for connected MCP servers.

Source: `internal/tui/slash.go`, `docs/reference.md` ("Slash commands",
"Tools"). Being added next: `/plan`, `/color`, `/doctor`, `/reload-skills`,
`/tasks`.

## 2026-12-12 — "Why typing a task in agents hub then entering the newly created session shows this" (✗ Failed: with no reason)

Two bugs. The hub started (and replied to) sessions with only the autonomy
mode and permission mode, dropping the rest of the conversation's execution
settings (model, effort, budgets) that a normal prompt sends, so the task
could run with the daemon's defaults and fail where a normal prompt works.
And the hub's session record did not carry the task's error, so the opened
view printed "✗ Failed:" with nothing after it. Both are fixed on dev
(`internal/tui/agents_hub.go`, `TestHubFailedSessionShowsReason`); a failure
now shows its reason. The exact error from your run could not be read
(the daemon runs as root), so if it still fails after updating, the message
will now say why.

## 2026-12-12 — "how can one run onlybash with localhost:4000"

The gateway at `localhost:4000` speaks the Anthropic Messages API and serves
`gpt-6-luna`. Two ways, both verified with OnlyBash 0.8.60:

1. Per shell, with environment variables (what every live test used):
   `ANTHROPIC_BASE_URL=http://localhost:4000 ANTHROPIC_MODEL=gpt-6-luna
   ANTHROPIC_AUTH_TOKEN=dummy ONLYBASH_PROVIDER=anthropic onlybash` (the
   gateway accepts any token). The daemon reads the environment when it
   starts, so run `onlybash restart` (with the same variables) if one is
   already running with other settings.
2. Saved in `~/.onlybash/settings.json`:
   `onlybash config set providers.local.api anthropic`,
   `… providers.local.baseUrl http://localhost:4000`,
   `… providers.local.apiKey dummy`, `… providers.local.discoverModels true`,
   `… provider local`, `… model gpt-6-luna`, then `onlybash restart`.

Found while checking: `"auth": "none"` (documented for keyless local
servers) does not work with `"api": "anthropic"`. The daemon logs
"anthropic: api key is required", and tasks fail with only "no model
provider configured". Use a placeholder key until that is fixed.

**Update (v0.8.61):** `"auth": "none"` now works for `anthropic` providers,
and `onlybash config add-provider gw --api anthropic --base-url
http://localhost:4000 --auth none --use` does option 2 in one step (verified:
"Hello"). Guide: `docs/guides/questions-answered.md#localhost-4000`.

## 2026-12-12 — "Subagent screen displays the transcript exactly like how the foreground agent displays it. Verify this."

Not quite, in v0.8.58. Tool lines, results, prompt, answer, colours and
spacing matched. A finished turn lacked the `Thought for …` and `✻ … for …
· tokens` lines, and a running one lacked the call in flight and showed the
spinner in the wrong place (`evidence/123`). v0.8.59 fixed that. v0.8.60
(P46) then made the match structural: the agent view replays the agent's
recorded events through main's own code, and `TestAgentViewMatchesMain`
requires byte-equal output (`evidence/124`). Guide:
`docs/guides/questions-answered.md#subagent-view`.

## 2026-12-12 — "Study also how onlybash can make configuration management easier, e.g. with onlybash config set ..."

What got in the way when I tried it: `config set` wrote invalid values (`api
opnai`, `defaultMode yolo`), there was no `config get`, no project scopes
and no restart hint, `config init` refused an existing file, and a gateway
took four or five commands. v0.8.61 adds `config add-provider`, `config
get`, `--project`/`--local`, `config check`, validation in `config set`, a
restart reminder, `settings.example.json` from `config init`, and
`docs/config-guide.md` (`evidence/125`). Guide:
`docs/guides/questions-answered.md#config-management`.

## 2026-12-12 — "Study also how different sessions of different providers can be managed, so that an anthropic session can be resumed while the user is also logged into chatgpt oauth."

Every conversation's agent records its own provider and model, and the
daemon builds that provider for it. So resuming already used the
conversation's provider, not the default. The gap was that the daemon kept
everything in memory. Switching the default needs `onlybash restart`, which
lost every conversation (`--resume` → 404). v0.8.61 saves them to
`~/.onlybash/daemon/state.json`. Verified: a conversation on the gateway,
then `provider chatgpt` and a restart, then `--resume` → "PELICAN"
(`evidence/126`). A conversation whose provider came only from environment
variables now fails with a message naming the `config add-provider` fix.
ChatGPT itself answered HTTP 429 (the plan's usage limit), so only the
routing to it was verified. Guide:
`docs/guides/questions-answered.md#several-providers`.

## 2026-12-12 — Which tools does the agent have, and should we keep them?

**Asked:** "give me a full list of all tools and ask me if we should keep them".

**Answer:** Always offered: `bash`, `transcript`, `write` (and `read`, `edit`, already being removed). Conditional: `task` (delegation available), `send_message` (messenger), `ask_user_question` and `exit_plan_mode` (interactive main conversation), `web_fetch`/`web_search` (unless web is off), `shell_output`/`kill_shell` (background shells), `skill` (skills exist), `auto_memory` (auto-memory on), `structured_output` (`--json-schema`), `finish` (guided mode), plus MCP tools from settings. **Decision:** remove `write` as well; keep all the others. Implemented in P58; guide: `docs/reference.md` (tool table).

## 2026-12-13 — Compaction indentation and foldable errors

**Asked:** "Compaction must not be indented… no tool call renders must be indented, indentation is reserved for outputs from that tool call"; then "Make error messages truncated but still expandable with Ctrl+o, just like how it looks like Claude Code".

**Answer:** The compaction rows were rendered with two leading spaces as if they were a `⎿` tool output; they are block openers and now start at column 0. Claude Code was studied live (its transcript cuts a long API error to ten wrapped rows, then `…` / `(ctrl+o to expand)`, and ctrl+o redraws it whole): OnlyBash now does the same — `✗ ` at column 0, hanging indent, fold past ten rows, ctrl+o expands (and refolds) the newest folded error in place, with precedence over the tool-group and agent targets. The provider error body bound rose from 512 B to 8 kB so expansion shows the whole reason. Evidence `evidence/143-long-errors-fold-and-expand.txt`; tests `TestCompactionRowsAreNotIndented`, `TestLongErrorFolds`, `TestCtrlOTogglesFoldedError`, `TestShortErrorNotFolded`. Requirements P73–P74.

## 2026-12-14 — Todo tool (issue #35)

**Asked (issue #35 / P56):** "Add a `TodoWrite`-style task list tool, model-visible, with progress rendered in the TUI."

**Answer:** Added `todo_write`, following Claude Code's TodoWrite contract: `content`, `status` (pending/in_progress/completed) and `activeForm`, the full list sent each call, at most one item in progress, 1–100 items. It is working memory, not operational state: saved to the session's `memory/todo.json`, carried into the next turn's `## Task list` prompt section (so it survives a new turn or a compaction), never used to rebuild task state. Each call emits `todo.updated` (documented in `docs/api.md`). The TUI draws `Todos (N/M)` with `■`/`▸`/`□` above the composer, updating in place and folding past six rows, and adds `· N/M todos` to the turn summary; `todo_write` shows as `● TodoWrite`. The prompt lists the tool but prescribes no workflow (the no-workflow test still passes). Tests `TestTodoWrite*`, `TestTodoToolRegistered`, `TestTodosCarryAcrossRuns`, `TestTodoRows`, `TestTodoEventUpdatesModelInPlace`; live `evidence/144-todo-tool-live.txt`. Requirement P75.

## 2026-12-14 — MCP OAuth and legacy SSE (issue #54)

**Asked (issue #54 / P75-roadmap):** "OAuth + SSE — browser-based OAuth for remote MCP servers (GitHub, Linear, …) plus legacy SSE transport support."

**Answer:** Both shipped as P76. Legacy SSE (2024-11-05 HTTP+SSE) is implemented and no longer refused (`transport_sse.go`). Remote servers that need a user's consent use `"auth": "oauth"`: OnlyBash discovers the authorization server (RFC 9728/8414), registers a client, runs the authorization-code grant with PKCE on a loopback redirect, stores the token in `~/.onlybash/mcp-auth.json` (0600, per server) and refreshes it silently; a rejected refresh asks for re-sign-in. `onlybash mcp login NAME` (with `--paste` for a headless machine) and `mcp logout`; `/mcp` shows auth state and offers Sign in / Sign out; tokens are never logged or printed. Tests `TestLegacySSEServer`, `TestOAuthFlowExchangesAndStores`, `TestOAuthRefresh`, `TestOAuthServerConnects`, `TestHeadlessLoginPaste`, `TestMCPLogoutAndLoginUsage`; live `evidence/145-mcp-sse-oauth-live.txt`. Requirement P76.

## 2026-12-14 — Subagent budget and mid-turn messaging (P77)

**Asked:** "Do NOT impose any budget on subagent" (a subagent failed "budget exceeded: tokens 106996…"); "User is unable to message a subagent midturn. All behaviour of the transcript/conversation must be identical regardless of foreground agent or subagent."

**Answer:** Subagents now run with no budget — tokens, cost, turns and wall time are all uncapped (`Unlimited`), and the parent's own limits are untouched. This also fixed a second gate found live: an unlimited run's system prompt printed a negative "remaining" budget, so the child model refused to run bash; it now reads "unlimited". Typing while viewing a still-running subagent now posts the message to that child's running turn (`POST /v1/sessions/{id}/messages`), read at its next tool boundary exactly as the main conversation does — no longer a separate follow-up task; if the child's turn already ended it falls back to a follow-up so the message is never lost. Tests `TestUnlimitedExecutionNoBudget`, `TestEffectiveExecutionUnlimited`, `TestPromptUnlimitedBudget`, `TestTypingToLiveSubagentPostsToTurn`, `TestTypingToEndingSubagentFallsBack`; live `evidence/146-subagent-unlimited-and-midturn.txt`. Requirement P77.

## 2026-12-14 — Queued UI parity for subagent messages (P78)

**Asked:** messages to subagents are delivered but "the UI that says it gets queued doesn't show up"; asked for parity between the foreground agent and the subagent views.

**Answer:** The agent view now shows a prompt posted to a still-running subagent with main's exact block — `❯ …` then `⎿  Queued · ctrl+x ctrl+s to send now` — and clears it when the child reads the message at its tool boundary, so the two views are identical (the delivery itself already worked; only the block was missing). Implemented in `internal/tui/agent_pending.go` (`addAgentPending`/`clearAgentPending`/`renderAgentPending`), wired through `agentPostedMsg`, and cleared from the child's `user.message` events. Tests `TestAgentPendingShowsThenClears`, `TestAgentViewBodyShowsPending`, plus an assertion in `TestTypingToLiveSubagentPostsToTurn`; live `evidence/147`. Requirement P78.

## 2026-12-14 — Remove all default limits (P79)

**Asked:** "REMOVE ALL WHAT SO EVER FUCKING LIMITS AND BUDGET" — after a main-conversation run died with "budget exceeded: tokens 2112695/2000000", which is the default main-agent budget.

**Answer:** The default execution config no longer caps anything — tokens, cost, turns and wall time are all unlimited (0), for the main agent and subagents alike; only the per-tool result cap (64 KiB) remains, because it bounds a single tool output rather than the run. A run without a budget still loads its memory files (fixed `memoryPromptLimit`). Caps are opt-in via `--max-turns`, `--max-budget-usd`, or execution limits in settings. Tests updated; live `evidence/148-no-default-limits.txt` shows a main turn's execution all zeros. Requirement P79.

## 2026-12-14 — Reopening a backgrounded session from the hub (P80)

**Asked:** after creating session A and backgrounding it, then session B and backgrounding it, going back to A from the hub showed `› From main` and a `main` row in the footer — not Claude Code behaviour.

**Answer:** A session opened from the agents hub is its own conversation in Claude Code (no `› From main`, no `main` row); a subagent delegated by main is what shows `› From main`. OnlyBash fixed this for `onlybash agents` (P70) but not for the hub opened with `←` inside `onlybash`: a backgrounded session has a real task id, so it fell through to the subagent view. Hub-opened entries are now marked (`subagentEntry.HubSession`) and get the same origin line and panel rules; a delegated subagent still reads `› From main`. Tests `TestChatHubSessionOpensAsOwnConversation`, `TestPanelSubagentStillFromMain`. Requirement P80; finding in `research/claude-code-agent-ux/interaction-map.md`.

## 2026-12-14 — Local executor path confinement and bypass permissions (P81)

**Asked:** The owner explicitly approved removing the local sandbox's workspace path-confinement and making bypass-permissions mode lift it, after false "workspace writes were denied" errors; "remove all limits".

**Answer:** Local bash no longer scans command arguments for absolute paths outside the workspace — any host path the daemon can read or write is allowed (fixing the false denials). The working directory (`ExecRequest.Dir`) is still confined to the workspace unless `AllowHostFS` is set, and the Docker executor still confines everything. `bypassPermissions` mode now forces `AllowHostFS` true for the run, so bypass also lifts the working-directory confinement; `auto` and `manual` keep it unless the agent sets `allow_host_fs`. Implemented in `internal/sandbox/local.go` and `internal/server/executor_mode.go` (`runPermissionMode`, `sandboxPolicyFor`), with tests `TestLocalPathConfinement`, `TestLocalAllowsHostPathsInCommands`, `TestSandboxPolicyForBypassLiftsHostFS`, `TestRunPermissionModeResolution`; docs `IMPLEMENTATION.md`, `ARCHITECTURE.md`, `EXTENDING.md`, `DECISIONS.md`. Requirement P81.

## 2026-12-14 — Long input wrapping and ask-dialog number keys (P82)

**Asked:** typing longer than the terminal width kept going on the same line instead of wrapping; and in the ask dialog, the typing cursor must show on the free-text ("Type something else") row when it is selected, and pressing 1–5 should select the option (5 just activates the cursor).

**Answer:** The composer now word-wraps a long prompt onto as many rows as the window needs, continuation rows indented under the text, with the cursor on the right row and column (`internal/tui/input_wrap.go`; a value that fits still uses textinput's own view). In the ask dialog, digit keys pick the numbered row — an option is selected and submitted as with Enter, while the free-text row's number only moves the cursor there so typing starts (digits typed there are text), and the `█` cursor shows on the free-text row as soon as it is selected (`internal/tui/questions.go`). Tests `TestWrapInput*`, `TestTypingLongPromptWrapsInView`, `TestCursorLandsOnWrappedRow`, `TestQuestionNumberKeysSelectOptions`, `TestQuestionFreeTextShowsCursor`; live `evidence/149`. Requirement P82.

## 2026-12-14 — Mouse escape fragments leaking into the input box (P83)

**Asked:** scrolling up and down filled the input box with text like `;12;20M[<65;9;19M...`.

**Answer:** Those fragments are SGR mouse reports (the wheel's `ESC [ < 64/65 ; col ; row M`). When a report is split across reads (common with a rapid scroll), bubbletea treated the short read as an event boundary — the lone ESC became the Escape key and the rest was typed into the composer. The TUI now wraps the terminal input in an escape-sequence reader that only hands bubbletea complete sequences, waiting briefly for the rest of a split CSI/SS3/OSC and never cutting one across a read boundary; the Esc key is still delivered promptly. Tests `TestEscapeReader*`, `TestSafeCut`, `TestCompleteEscape`; live `evidence/150`. Requirement P83.

## 2026-12-15 — Ctrl+c, `-c` and "attach" back; every session in the hub; /status; goal notes (P84)

**Asked:** "It looks like ctrl + c on agents hub then `onlybash -c` doesn't attach back the session but actually cancel the turn and 'attach' back." Plus: "Fix this too. It make all session attachable via agents hub." (a `/status` of a viewed session read `Session ID: (starts with the first message)`, `Session kind: interactive`); and "Goal achieved doesn't disappear."

**Answer:** Two things were happening, and the diagnosis was the reverse of the guess: ctrl+c (and esc) **only closed the terminal's event stream** — they never told the server — so the turn kept running, and the cancellation events only appeared once the next task was submitted. `onlybash -c` then attached to that still-running turn, which is why it looked like "attach back" and why the cancel seemed to come from attaching. Measured live in an isolated daemon: `GET /v1/tasks/{id}` was `RUNNING` both before and after ctrl+c. `model.interrupt()` now also calls `POST /v1/tasks/{id}/cancel`, so stopping is recorded for every terminal, and a reattach shows `Error: command interrupted: context canceled`; ctrl+c with queued input stops the turn rather than silently switching to "send now" (ctrl+x ctrl+s keeps that meaning). Separately: the hub and `onlybash agents --json` only listed sessions with a top-level task in the current directory, so a named or background session whose turn ran elsewhere (or never ran) could not be seen or opened — both now also list named sessions in this directory and background sessions, and a task-less named session opens as `› Session <id>` / `Message @<name>…`. `/status` now names the session on screen (id, `background job · attached`, its directory, agent and goal) instead of the main conversation's. And a new `/goal` on a viewed session no longer carries the previous goal's `✔ Goal achieved` / `not met` lines. Tests `TestInterruptCancelsOnServer`, `TestCtrlCWithQueueStopsTurnAndKeepsQueue`, `TestNewGoalClearsPreviousNotes`, `TestAgentsJSONListsNamedSessionsWithoutTasks` (each mutation-checked); live `evidence/151`, `evidence/152`. Requirement P84.

## 2026-12-15 — `/model` does not work; scope; warning not blocker; short notification (P86)

**Asked:** "`/model` doesn't work in onlybash, this is so fundamental and you cannot get it right, make sure you write a gate." Mid-turn: "a user cannot choose a different model only for this session or set a default for future sessions"; the launch stopped with `provider "opencode" is not ready (no API key or sign-in)` — "This should be a warning not a blocker"; and `⎿ Set model to gpt-6-luna (chatgpt)` — "This should be a short notification".

**Answer:** `/model` updated the launch agent and settings, but turns read only the agent's model and the executor ignored `Session.Model` (`settings.json` said `deepseek-v4.1-flash-free`/`opencode` while `AGT Website` answered "I'm GPT-6 Luna"), and when viewing a hub session it patched the launch agent instead of the viewed session. Now the session's stored model/provider is the source of truth for its turns (`PATCH /v1/sessions/{id}` with `model`/`provider`; executor, compaction, goal checks and subagents read it first; survives reattach/restart), and `/model` targets the conversation on screen, reading its current model from the server for the `current:` line, cursor and `✔`. Enter saves the default for new sessions and applies it here; Tab toggles to "this session only" and Ctrl+S applies session-only at once — session-only never writes settings or the launch agent. The result is a toast above the prompt instead of a transcript line. Launching with an unready provider now warns (`⚠ provider "opencode" is not ready … launched anyway; use /model …`) and opens the TUI; `/status` and `-c`/`attach` show the session's model. The gate is `scripts/model-gate.sh` (`make gate`, CI `Model gate`): four end-to-end `TestModelGate*` tests against a real server, a stub model endpoint recording each requested model, and the TUI's own keys; it fails on missing tests and on the two root-cause mutations. Live `evidence/153-model-session-and-default.txt`, `evidence/154-unready-provider-warning.txt`.

## 2026-12-15 — ctrl+x ctrl+s must not cancel the current tool (P87)

**Asked:** "ctrl x ctrl s must not cancel the current tool, study how clahde ckde does jt." (with a transcript showing a running `Bash(cd website && node - <<'NODE')` becoming `■ cancelled` followed by `❯ use bun` as a new turn).

**Answer:** Claude Code changed send now (ctrl+enter, or ctrl+x ctrl+s) to move running tools to the background instead of cancelling the turn (2.1.281; subagent view 2.1.286; background agents keep running 2.1.292/2.1.319). OnlyBash now does the same: ctrl+x ctrl+s posts the queued prompts to the running turn (`POST /v1/sessions/{id}/messages`) and moves the foreground shell the turn waits on to the background (`POST /v1/tasks/{id}/background`), so the `Bash(...)` tool returns "manually backgrounded", the command keeps running, and the turn reads the prompts at its next tool boundary — no cancellation and no `■ cancelled`. Slash commands and `!` lines stay queued for the turn's end. Esc and ctrl+c remain the ways to cancel. Implemented in `internal/tui/input_queue.go` (`sendQueuedNow`, `takeSteerable`), `internal/tui/app.go`, `internal/tui/agent_pending.go`; tests `TestSendNow*`, `TestQueuedCommandAndMessage`; docs `docs/tui.md`, `docs/api.md`; research `research/claude-code-agent-ux/interaction-map.md`. Requirement P87.

## 2026-12-15 — slash-command pickup and argument hints (P88)

**Asked:** "`/goal /<any-other-command>` must trigger the command pick up. `/<skill> [$ARGUMENTS]` must trigger the argument hints."

**Answer:** A `/` that opens a word anywhere in the prompt now opens the command menu on the token under the caret, as Claude Code (`COMP-15`): typing `/goal /st` lists `/status` (and anything matching `st`), Tab completes it to `/goal /status` without touching `/goal `, and `hi /st` completes to `hi /status`. A slash inside a path or URL (`src/agt/tui`) opens nothing. Once a command or skill name is complete and a space is typed, its argument hint shows dim after the prompt (`/goal  [<condition> | clear]`, `/effort  [low|medium|high|xhigh|max|auto]`, a skill's `argument-hint: "[env]"` → `/deploy  [env]`) and disappears as soon as an argument is typed; a skill with `$ARGUMENTS` but no `argument-hint` shows none, as in Claude Code. Implemented in `internal/tui/slash.go` (`slashToken`, `acceptSlashToken`, `menuFilter`, `commandArgumentHint`, builtin `Hint` table), `internal/tui/app.go`, `internal/tui/paste.go`; tests `internal/tui/slash_hints_test.go`; docs `docs/tui.md`, `docs/skills-and-mcp.md`; research `research/claude-code-agent-ux/interaction-map.md`; evidence/155. Requirement P88.
## 2026-12-19 — Fix unbracketed multiline paste to match Claude Code

**Asked:** “Work toward this goal and stop when it is met: Fix it so it is aligned with claude code.”

**Answer:** In a tmux comparison using Claude Code 2.1.352 and OnlyBash with `localhost:4000` / `gpt-6-luna`, a three-line unbracketed paste was interpreted by Claude Code as three Enter-separated prompts; OnlyBash initially collapsed the newlines into one line. The fix treats LF/CRLF in both bracketed and unbracketed paste events as Enter-separated prompts: the first line submits, and later lines enter the existing prompt queue. Tests cover each path. Regression coverage is in `internal/tui/paste_test.go`; the implementation is in `internal/tui/app.go`. *(Updated 2026-12-19, P107: the bracketed half was wrong. Claude Code keeps a bracketed paste in the prompt; see the entry "Paste in the input bar vs Claude Code" below.)*

## 2026-12-19 — "conflict: task is not finished (state RUNNING) (status 409)"

**Asked:** "Fix this error." (the TUI showed the 409 after a turn)

**Answer:** It was a race in the daemon. The runtime's `task.completed` event reached the TUI before the executor saved the task as COMPLETED. The TUI then asked for the result and the API refused with 409 because the task was still RUNNING. Now the daemon writes one `task.completed`, and only after the state is saved. The TUI also falls back to the answer carried in the event. Restart the daemon to pick up the fix. Requirement P106.

## 2026-12-19 — Paste in the input bar vs Claude Code

**Asked:** "Align onlybash pastes in Input Bar with that of claude code."

**Answer:** Measured live against Claude Code 2.1.353, a bracketed paste never sends anything by itself. Text with up to 2 line breaks and 800 characters goes into the prompt as typed. Longer text becomes a `[Pasted text #N +K lines]` token, and the footer says "paste again to expand". Pasting the same text again expands the token. Backspace deletes the token whole, and the arrow keys step over it. Enter sends the full text, and ↑ history shows the token again. OnlyBash now does the same. This replaces P92's line-per-prompt paste, which came from an unbracketed tmux test. Requirement P107; evidence `evidence/164-paste-parity.txt`.

## 2026-12-19 — Ctrl+C on a prompt with text

**Asked:** "Ctrl+C on a prompt with text in it gets OnlyBash ready to exit. Claude Code clears the prompt instead. Align with claude code then commit and push"

**Answer:** It now behaves as in Claude Code 2.1.353, measured live. Ctrl+C on an idle prompt with text clears it and saves the text to ↑ history. The footer shows `ctrl+c again to exit`, and a second ctrl+c then quits. While a turn runs, ctrl+c stops the turn and keeps your draft. Requirement P108.

## 2026-12-19 — Backspace stops at a pasted line; ctrl+j does nothing

**Asked:** "I pasted [two lines] … But i can only backspace until [the start of the second line]. Ctrl J doesnt work too."

**Answer:** The earlier lines of a multi-line prompt were fixed rows that no key could reach. Now the prompt is edited as in Claude Code 2.1.353, checked with the same keys in both. Backspace at a line's start joins it to the line above, and Delete at the end joins the next. Ctrl+J breaks the line. ←/→ cross line ends. ↑/↓ move between lines; on the first line ↑ recalls history. Requirement P111.

## 2026-12-19 — "what is your socket address?" / a control socket per session

**Asked:** (goal) "each onlybash session must control socket so that codex, claude code and other sessions can communicate directly to it via uds." (Earlier, a session asked "what is your socket address?" answered that it had none.)

**Answer:** Every session now has a Unix domain socket: `$XDG_RUNTIME_DIR/onlybash/<session-id>.sock`, or `/tmp/onlybash-socks-<uid>/<session-id>.sock`. The model is told its address, so it can answer that question. `onlybash sockets` lists them all. `onlybash msg <session> "…" [--wait]` sends a message, and `--status` asks the session's state. Codex and Claude Code can run those commands or write newline-delimited JSON to the socket themselves. Another OnlyBash session uses `send_message to="uds:…"`. Only your user can connect. Protocol: `docs/control-socket.md`. Requirement P112.

## 2026-12-19 — Can an agent start another OnlyBash session?

**Asked:** (P116) implement wave 1 of the sessions PRDs.

**Answer:** Yes, on the per-user daemon. `spawn_session` starts a background session with its own agent in an existing folder; the spawner gets a status notice when that session's turns end, and `session_status` follows, reads or stops only the sessions it spawned. Spawned rows show `↳ <spawner>` in the hub, and `onlybash session list --spawned-by` lists them. Turn it off with `spawnSessions: false`. Details: `docs/guides/questions-answered.md` and `docs/api.md` ("Spawned sessions").

## 2026-12-19 — Wave 2: sessions on other machines; the socket in /status

**Asked:** (goal, P117) "Complete wave 2 and also /status must show the socket address too." The owner also gave an SSH box for live testing.

**Answer:** Done. A run can start a session on another OnlyBash server named in your user settings `remoteHosts`: `spawn_session {host: "box", workspace: {dir | git url | from_local}}`. Your daemon keeps a mirror `box:<id>`, follows the host, and gives the spawner one notice per finished turn, including after a disconnect. `send_message`, `session_status` and `onlybash attach|logs|stop|rm box:<name>` reach it through the daemon's proxy, which adds the host's token. The hub shows `@box` and `⚠ unreachable`, and the footer reads `← n agents · k on box`. New commands are `onlybash remote list|test|login|add`. `/status` has a `Control socket` row with the session's `uds:` address, or why it has none. Live run: this machine ↔ the SSH box over an SSH tunnel, evidence in `evidence/remote-sessions-wave2/`. Guide: `docs/guides/questions-answered.md` ("Can an agent start a session on another machine?", "Where do I see my session's socket address?").

## 2026-12-19 — What must users do so OnlyBash can spawn remote sessions? Can the LLM?

**Asked:** "so what must users do to enable onlybash to spawn remote sessions? can the llm spawn remote sessions?"

**Answer:** Yes. The model calls `spawn_session` with `host`, but only to a host the user has set up. To set one up, run `onlybash server` on the other machine with `ONLYBASH_API_TOKEN` set, and reach it over https (or an SSH tunnel to loopback). Then run `onlybash remote add <name> --url … --allow-spawn`, then `onlybash remote login <name>`, then `onlybash remote test <name>`. `allowSpawn` is off by default, project settings cannot add hosts, and the host can refuse with `acceptRemoteSpawn: false`. Gap: nothing stops the agent's own shell from editing `~/.onlybash/settings.json` (bypass mode does not ask), and settings are re-read on every call. Guide: `docs/guides/questions-answered.md` ("Can the model start remote sessions by itself? What must I set up?"); `docs/configuration.md` ("Remote hosts").

## 2026-12-19 — How many waves are left?

**Asked:** "how many waves left"

**Answer:** In the session-spawning series (PRDs 008–016), two waves are left. Wave 3 is SSH-only hosts (PRD-013, scenario S11). Wave 4 is cluster fabric inbox execution (PRD-014, S12), which also completes PRD-016. Waves 1 and 2 shipped in v0.8.115 and v0.8.116. The `/goal-flow` series (PRDs 017–027) has four waves, none started. The live tracker is `docs/prds/README.md`.

## 2026-12-19 — "is your answer in the docs?"

**Asked:** "is your answer in the docs?" (about what users must set up for remote sessions, and whether the LLM can start them)

**Answer:** Partly, at first. The setup steps and guardrails were in `docs/configuration.md` ("Remote hosts") and the guide. The step to run the server on the host, and the caveat that an agent's shell could add a host, were missing. Both were added in PR #138: the guide's "Can the model start remote sessions by itself? What must I set up?", and configuration.md. Since wave 3, a host reachable only by SSH needs no server step at all (guide: "Can I use a machine I can only reach by SSH?").

## 2026-12-20 — "how is it going?"

**Asked:** "how is it going?" (during goal-flow wave 3)

**Answer:** Wave 3's code (PRDs 024 and 025) was done and its live run with gpt-6-luna had finished: 13 captures in `evidence/goal-flow-wave3/`, six bugs found and fixed. The targeted tests were running, then docs, the PR into `dev` and the release. The owner's new request in the same message, a dark background on user messages as in Claude Code, was logged as P122 to ship right after wave 3. Progress for any goal-flow wave is in the tracker in `docs/prds/README.md`.

## 2026-12-20 — "why are you stuck."

The reported turn failed with ChatGPT HTTP 429 `usage_limit_reached`, not an agent answer. Investigation also reproduced buffered transport errors being discarded, stream closure being reported as success without a terminal event, and nested ChatGPT SSE quota diagnostics reduced to `chatgpt: `. The error-feedback fix preserves those diagnostics and explains quota recovery separately from temporary rate limiting. Evidence: `internal/tui/error_feedback_test.go`, `internal/model/codex_error_feedback_test.go`, and `PROGRESS.md` P124. Full build, vet and race tests pass; PR publication is tracked in `PROGRESS.md`.

## 2026-12-20 — "tell me how much ram onlybash uses"

Measured live RSS with `ps -eo pid,comm,rss,args`: daemon PID 3779217 uses 45,224 KiB (44.2 MiB), current `onlybash -c` terminal PID 3779206 uses 22,700 KiB (22.2 MiB), together 66.3 MiB. Two other OnlyBash processes use 15,612 and 16,536 KiB; all four total 97.7 MiB. RSS is a point-in-time resident-memory measure; summing processes may double-count shared pages. This is not a peak-memory benchmark.

## 2026-12-20 — Prompt caching for OpenAI, then all providers

**Asked:** "please do the goal now to enhance prompt caching for openai provider in onlybash", then "enhance it for all providers".

**Answer:** All three provider wires now request longer cache lifetimes and read back every cache-hit shape. OpenAI/Azure chat-completions and the ChatGPT Responses API send `prompt_cache_key` as before and add `prompt_cache_retention: "24h"` when `promptCacheTTL` is `1h` or the new `24h` (the responses also carry `prompt_cache_key`). Usage parsing now reads DeepSeek's `prompt_cache_hit_tokens`/`prompt_cache_miss_tokens`, the Responses `input_tokens_details.cached_tokens`, gateways' `cache_read_input_tokens*` and `cache_creation_input_tokens`/`cache_write_input_tokens`; hit tokens are normalized so they are not billed twice. Anthropic's 4 breakpoints carry the TTL and map `24h` to its own 1h maximum. The runtime meter now accumulates cache-write tokens. Evidence: `internal/model/cache_test.go` (`TestOpenAIPromptCacheRetention`, `TestOpenAIUsageCacheAccounting`, `TestCodexCacheKeyRetentionAndUsage`, `TestPromptCacheTTLValues`), `TestMeterAccumulatesCacheWrites` in `internal/runtime/loop_test.go`; docs in `docs/configuration.md` ("Context: output cap, prompt caching, compaction") and `docs/guides/questions-answered.md` ("How do I keep prompt caching on and make it last longer?").

## 2026-12-21 — Permission modes during goal flow

**Asked:** "Permissions modes should be changeable during goal flow."

**Answer:** Shift+Tab now cycles the permission mode while the goal-flow Goals sheet or a phase's question dialog is open, and a mode changed during an active goal-flow overrides that run's phase mode ceilings (including the read-only clarify, goal-decision and summary phases) at the running phase's next tool call, persisting across later phase turns. A mode selected before the flow starts still respects those phase ceilings for that run, managed settings restrictions still apply, and starting a new run clears the previous override. Requirement P140; guide: `docs/guides/questions-answered.md` ("How do I change permission mode while `/goal-flow` is running?").

## 2026-12-22 — Are all PRDs completed?

**Asked:** "So all PRDs have been completed?"

**Answer:** The PRDs of this goal (044–053) are implemented and released (044–045 in v0.8.138, 046–053 in v0.8.139); 043 is the study that planned them and has nothing to build. Each shipped its core, but some items were cut back and are listed in the PRD's "Implementation notes": no tmux captures yet for the live output tail, ctrl+r and ctrl+g; 049 loads earlier messages in one background fetch, not by scroll; 052 has no `/restart-daemon` and does not refuse new tasks while draining; 053 has no `install.sh` offer and no model/MCP/skill completion. Across all PRDs, two older ones remain open: 026 (CLI, background, settings for goal flow) not started, and 027 (goal-flow verification) in progress (wave 4 open).

## 2026-12-22 — What must we do next?

**Asked:** "What must we do next"

**Answer:** In order: (1) live-check the v0.8.139 features in a real terminal and save tmux captures to `evidence/` (live tail, ctrl+r/ctrl+g, tail-first resume, daemon upgrade notice, shell completion), since only unit tests cover them; (2) fix the intermittent `TestDelegationRequestSpawnsSessionAndResponds` failure, which has failed release CI twice; (3) build PRD-026 (goal flow in `-p`, `--bg`, settings), which closes goal-flow wave 4 and PRD-027's last scenarios (S12, S15); (4) finish the cut-back items from 049, 052 and 053 if wanted. P152's row was stale and is now ✅.

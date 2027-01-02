# Interaction map: experiments

Each experiment ran in tmux against the real Claude Code v2.1.345. Captures
are in `screenshots/` (`cc-*` for Claude Code, `evra-*` for EVRA,
`compare-*` for the side-by-side run).

## E1. Two parallel background agents (110x45)

* **Initial:** empty prompt, footer `⏵⏵ auto mode on (shift+tab to cycle) · ← 1 agent`.
* **Action:** ask for two general-purpose agents in one message.
* **Result (cc-01):** a `● Agent(<desc>)` line per agent, each followed by
  `⎿  Backgrounded agent (↓ to manage · ctrl+o to expand)`. The spinner
  continues (`✻ Fermenting… (16s · ↓ 117 tokens)`). The footer gains
  `· ↓ to manage`, and a panel appears under it:
  `● main` / `◯ general-purpose  Run alpha file read   6s · ↓ 14.7k tokens`.
* **Loading:** a second row shows `0s` with no tokens until its first
  response arrives.
* **Wait:** the parent says it will report, then shows
  `✻ Waiting for 2 background agents to finish`.
* **Completion (cc-04):** `› Message from @general-purpose (ctrl+o to expand)`,
  then `● Agent "Run beta file read" finished · 13s`. The finished row leaves
  the panel immediately, and the footer shows `/tasks to see subagents`.
* **Error:** the classifier blocked beta's command. The *agent* reported
  "blocked"; the row and notice stayed "finished". There is no failed state
  for an agent that ran to completion with a bad outcome.

## E2. Panel navigation and the agent view

* ↓ on an empty prompt → hint line `↑/↓ to select`, `❯ ● main` selected
  (cc-06). The status line is replaced by the hint.
* ↓ again → `❯ ◯ general-purpose …`, hint `enter to view · x to stop` (cc-07).
  The selected row is bright blue (SGR 94) and bold.
* Enter → the transcript area shows the agent (cc-08): `› From main`, the
  agent's prompt as `❯ …`, a live `● Thinking for 6s, reading 1 file…` with a
  `⎿  Preparing the next listing` sub-line, and the spinner. The prompt's
  upper rule ends in `── Count and list files ─`, the placeholder becomes
  `Message @general-purpose…`, and the hint reads `↑/↓ to select · ctrl+x
  ctrl+k to stop all agents`. In the panel, `◯ main` and `● general-purpose`
  (● = on screen).
* Esc → focus returns to the prompt, the view is kept, and the footer reads
  `esc to stop · ← 1 agent · ↓ to manage` (cc-09).
* ↓ then Enter on `main` → back to the main transcript (cc-10).
* **Limitation found:** ↑ in the prompt recalls history, and Enter then sent
  the recalled text to the viewed agent, which resumed it
  (`● Agent "…" was resumed by the user`, cc-11).

## E3. Four agents, long description, narrow terminal (160x45 → 70x30)

* Four spawns, staggered (cc-15). The long description fills the row.
* At 70 columns (cc-16), the description truncates with `…`, the metrics
  column stays right-aligned, and the footer is ellipsised (`← 1 age…`).
* The running row's label switched from its description to its current
  activity, "Reading ccstudy directory" (cc-17).
* An agent without Glob could not list a directory and said so in its answer
  (cc-18). A missing file was reported the same way. Neither produced a
  failed visual state.

## E4. `/tasks`

* With an agent that finished within 30s (cc-13): `Background` / `Completed`
  / `❯ ✔ Count and list files   done · gpt-6-luna` / `Earlier in this session
  (3)` / `↑/↓ to navigate · enter to view · esc to close`.
* With nothing recent (cc-19): `No tasks currently running` and a selected
  `❯ Earlier in this session (4)` with the hint `enter to show · esc to close`.
* Expanded (cc-20): rows `<desc>   general-purpose · started 2m ago · last
  active 1m ago`.
* Enter on a row opens the agent view (cc-14).

## E5. Agents hub (←)

* With the shared daemon: ← → `∷ Backgrounding after the current tool
  finishes… · → to stay here`, then the gateway error (cc-11, cc-12).
* With an isolated config dir (cc-22): a full-screen hub. The current session
  moves to the background ("Your session moved to the background · enter to
  open · esc to return · ctrl+c twice to exit and end it"). Groups Needs input
  / Working / Completed with explanations, a new-session prompt, and the
  footer `? for shortcuts`. `?` (cc-23) shows the shortcut grid.
* **A session opened from the hub is its own conversation, not a subagent of
  `main`.** In the hub the operator's own session is the row `✻ current
  session` (cc-22); opening any session enters *that* session's transcript.
  It does not render `› From main` and it does not list a `main` row under
  the transcript the way a subagent's view does (cc-08, cc-14: those are a
  *child* subagent spawned by main, which does show `› From main` and the
  `◯ main` row). Onlybash's `onlybash agents` matched this (P70), but the
  **in-chat** hub (← in `onlybash`) still showed `› From main` and a `main`
  row for a backgrounded session reopened from it — fixed in P80 by marking
  the hub-opened entry and applying the same origin line and panel-row rules
  for it. Since card #544 the terminal goes over to the session instead (E5a).

## E5a. Opening another session (2.1.355, 2027-01-01, 100x34, a stand-in model)

* `←` on an empty prompt and `Ctrl+Z` open the hub: `Your session moved to the
  background · enter to open · esc to return · ctrl+c twice to exit and keep it
  running`. The selected row is the conversation just left (`enter to return`).
* Enter on another row opens it as an ordinary conversation: the start screen
  with that session's folder, its transcript, its name on the input rule, `← for
  agents` in the footer. No head line, no `main` row.
* `/rename`, `/status` and everything else act on it. `/status` has the kind
  `background job · attached`.
* `Esc` in an idle opened session does nothing. In the hub it returns to the
  conversation the terminal began with, also after a second session was opened.
* A turn, a queued prompt and a `!` command of the conversation left go on and
  are there on the way back.
* A session of another folder opens with that folder on the start screen, and
  its commands run there. The folder had been trusted before (`claude --bg` does
  not start in one that is not).
* With a permission question open `←` does nothing; `Ctrl+Z` opens the hub, where
  the session is under `Needs input` with `approve Bash: …`. Another session does
  not show the question. Enter on the row, or `Esc`, brings it back, open as it was.
* `/tasks` lists copies made with `/fork` under `Forks`: `x` stops one, Enter did
  nothing on a running one. OnlyBash opens it there.

## EVRA equivalents (after implementation)

| Experiment | EVRA capture |
| --- | --- |
| E1 spawn and panel | evra-01, evra-10 (five agents), compare-01-evra |
| E2 navigation and view | evra-02 (focus), evra-03 (running view), evra-04 (finished view) |
| Send to an agent | evra-05 (follow-up running), evra-06 (answer) |
| Back to main and notices | evra-07 |
| E3 narrow and stop | evra-11 (x stop), evra-12 (70x30) |
| E4 `/tasks` | evra-08 |
| E5 hub | evra-13 (old hub, live sessions), evra-14 (rebuilt hub, new-session prompt) |

## Send now (Ctrl+X Ctrl+S / Ctrl+Enter)

* **Observed in the composer-keys changelog study** (`claude-code-parity/docs/research/tui/source-notes/claude-code-composer-keys-changelog-extract.md`, §3): `2.1.275` added the send-now key; `2.1.281` changed send now to **move running tools to the background instead of cancelling the turn**; `2.1.286` moves a subagent view's running command to the background and moves a skill's own shell command to the background instead of ending it; `2.1.292` / `2.1.319` fixed send now ending background agents (they keep running); `2.1.312` added clicking the hint to send. Only queued prompts are steered; slash commands still run when the turn ends (`2.287`).
* **Behaviour to match:** queued prompts reach the running turn at its next tool-round boundary; a foreground shell/child command the turn is waiting on moves to the background (the tool result then reports it backgrounded, the shell keeps running), and the turn itself is never cancelled. The TUI still shows the queued block (`❯ …` / `⎿ Queued · ctrl+x ctrl+s to send now`) until the turn reads the prompts (`user.message`).
* **OnlyBash implementation:** `internal/tui/input_queue.go` `sendQueuedNow` / `takeSteerable` post each steerable queued prompt to `POST /v1/sessions/{id}/messages`, then `POST /v1/tasks/{id}/background` for the foreground shell; `CancelTask` is never called. Same in an agent view (`backgroundAgentShell`). Tests `TestSendNowSteersWithoutCancelling`, `TestSendNowKeepsCommandsQueued`, `TestSendNowBeforeSessionKnown`, `TestSendNowInAgentViewBackgroundsChild`, `TestSendNowToolBoundaryLive`.
* **Beside a `!` command (2.1.355, seen in tmux on 2 January 2027):** messages, `!` lines and `/clear` typed while it runs are queued. Its output starts a turn, then the messages go together as one turn, then the next `!` line. Here `Ctrl+X` `Ctrl+S` interrupts the command, `Ctrl+B` twice moves it to the background, and `Esc` puts its line back into the prompt. It does so also when only a `!` line waits. The output drawn so far goes from the screen, only `Interrupted` stays. OnlyBash queues and stops the same way (`evidence/card-538/together`).

## Slash-command pickup mid-prompt and argument hints (COMP-15/16)

* **Probed live** in Claude Code 2.1.347 in tmux (`/tmp/cc-hint-probe`): `2.1.346` probes showed the same. `hi /st` opens the command menu on the token after the space and Right/Tab completes only the token, leaving `hi ` intact (`hi /status +5` is the hint row's "+5 more matches" counter). `/goal /st` does the same after `/goal `: Tab completes `/goal /status`, Enter there runs `/goal` with `/status` as its condition (Claude Code's `/goal` takes a condition), and `/goal /mod` ghosts `/model`. A slash inside a path/URL (`src/agt/tui`) opens nothing. A `/` followed by a space (`a / b`) opens nothing.
* **Argument hints:** after a completed command name and a space, a dim syntax hint follows the prompt and clears as soon as any argument character is typed. Builtins observed in 2.1.347: `/help [command]`, `/model [model]`, `/compact <optional custom summarization instructions>`, `/goal [<condition> | clear]`, `/config [key=value]`, `/autocompact [auto|<tokens>]`, `/mcp [reconnect|enable|disable (<server>|all)]`, `/clear [name]`, `/rename [name]`, `/export [filename]`, `/background [prompt]`, `/effort [low|medium|high|xhigh|max|auto|ultracode [on|off]]`, `/context [all]`, `/btw [question]`, `/plan [open|<description>]`, `/doctor [prompt-audit [<path>]]`, `/color [red|blue|green|yellow|purple|orange|pink|cyan|default]`, `/resume [session ID or search term]`, `/branch [name]`, `/add-dir <path>`. Commands with no arguments (`/status`, `/usage`, `/skills`, `/recap`, `/tasks`, `/keybindings`, `/statusline`, `/theme`, `/rewind`, `/diff`, `/init`, `/permissions`, `/copy`, `/reload-skills`, `/exit`) show none. A skill's `argument-hint` frontmatter shows verbatim (`argument-hint: "[env] [--force]"` → `/probe2  [env] [--force]`); a skill without `argument-hint` shows none even when its body uses `$ARGUMENTS`.
* **OnlyBash implementation:** `slashToken`/`acceptSlashToken` (`internal/tui/slash.go`) find the `/token` under the caret anywhere in the prompt (word-opening slash, no whitespace to the caret; rune offsets as textinput reports them), `menuFilter` feeds the token to the menu, Tab and Enter accept only the token (whole-draft commands add a trailing space; a whole-draft command with no hint runs on that Enter as before). `slashCommand.Hint` carries each builtin's syntax and skills keep their frontmatter hint; `commandArgumentHint` shows it dim after the prompt when the input is exactly one command name plus a space. `isPath`/URL/`a / b` never open the menu. Tests `TestSlashTokenFindsCommandAnywhere`, `TestAcceptSlashTokenReplacesOnlyTheToken`, `TestGoalNestedCommandPickup`, `TestMidPromptSlashCompletionKeepsPrompt`, `TestSlashInsidePathDoesNotOpenMenu`, `TestArgumentHintForBuiltin`, `TestArgumentHintForSkill`, `TestMenuAcceptKeepsArgumentCommandsOpen`, `TestSkillWithoutHintStillRunsOnEnter`.

### Mention picker after a command (P89)

Probed Claude Code 2.1.347 live in tmux: typing `/compact @` or `/goal @` opens
the same `@` mention popup immediately after the command's trailing space — the
command stays in front of the token — with files and directories marked `+`
(`+ main.go`, `+ sub/`), agents marked `*` (`* claude (agent)`), and MCP
resources marked `◇ server:uri`. OnlyBash's picker (`internal/tui/mention.go`)
opens in the same positions and matches agents, git repositories, MCP servers
and workspace files; `Enter` or `Tab` accepts the highlighted row.

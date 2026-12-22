# Agnes Code: study for OnlyBash

Studied 2026-12-22 against OnlyBash `3c1a45e` (0.8.140). Nothing was
installed, run or signed in to. Product behaviour below comes from reading
docs and source, not from using the product. OnlyBash gaps also come from
reading code; none was reproduced.

Labels: **verified** = read in the official site, docs or repository;
**reported** = second-hand. "Verified" means the maker documents it, not that
it was seen working.

## 1. What it is

### Identification

**Agnes Code** (also "AgnesCode") is the closed-source desktop agent workspace
from Agnes AI. Confidence that this is the intended product: **high, about
95 %**. The maker's own site has a product page with that exact name, and the
maker's docs use it throughout.

| Evidence | Source | Status |
| --- | --- | --- |
| Product page, listed in the sitemap | <https://agnes-ai.com/agnescode> | verified |
| Official docs, "Agnes Code v2.0.3" | <https://agnescode-docs.agnes-ai.com/> | verified |
| Installer feed: 2.0.3, dated 2026-12-18 | <https://cos-agnes-code.agnes-ai.cn/release/latest/latest.yml> | verified |
| GitHub release hub: says it holds no product source; stuck at 1.0.26 (2026-07-24) | <https://github.com/AgnesAI-Labs/AgnesCode> | verified |
| Page copy: "Agnes Code 2.0", "Powered by Agnes Harness (AGH)" | <https://agnes-ai.com/locales/en/common.json> (`download.hero`, `download.v2.agh`) | verified |

Same or similar names, **not** this product:

- `agnescode` on npm (ViviQuan), a community OpenCode fork, MIT:
  <https://github.com/ViviQuan/agnescode>. If the owner meant a *terminal*
  agent, this is the likeliest alternative; it claims little beyond OpenCode.
- `agnes-coder` on npm, `kiwiar-ai/agnes-code` on GitHub (credited to "Kiwi"),
  and assorted Agnes model/media plugins.

### Two layers, two confidence levels

| Layer | What can be read | Used here for |
| --- | --- | --- |
| Agnes Code 2.0.3, closed desktop app (Windows, macOS) | User guide only | What the product offers |
| Agnes Harness (AGH), its stated execution layer, open source | Source and docs at commit `033863d38c571a2f3791f607079d825aed7317a4` (2026-12-21) | Mechanics |

**Important limit.** Agnes says the app is powered by AGH, and the app's docs
name AGH plugins, RSI and `/refine`. Which AGH commit, defaults or plugins ship
in the app is **not public**. AGH's own limitations page says that repository
has no desktop client. So every mechanism in section 3 is an *AGH* fact; that
Agnes Code behaves identically is an inference.

AGH is Apache-2.0 with exceptions in `NOTICE`, calls itself a pre-alpha
developer preview, and has no public npm release. No AGH code or prompt text is
copied here.

Unverified or conflicting:

- **CLI and Linux.** Site strings mention a CLI and a Linux build, but the page
  links only macOS and Windows installers and the docs cover only those. No
  official CLI package was found. (AGH has a CLI and TUI, built from source.)
- **1.x internals.** A third-party reverse-engineering repository reports a
  Goose-derived Electron app (reported:
  <https://github.com/vibe-coding-labs/AgnesCodeReverseEngineering>). It
  predates 2.0 and is not relied on.
- No changelog for 2.0.x was found.

AGH paths below are relative to
`https://github.com/AgnesAI-Labs/agnes-harness/blob/033863d38c571a2f3791f607079d825aed7317a4/`.
App docs are relative to
`https://agnescode-docs.agnes-ai.com/agnes-code-guide/`.

## 2. Distinctive features

| Feature | In Agnes Code (app docs) | Mechanics (AGH) |
| --- | --- | --- |
| Task Experience (RSI): reviews work, keeps lessons, turns them into skills | verified, `workshop`, `memory` | `docs/guide/refinement.md` |
| Scheduled tasks | verified, `scheduled` | `docs/guide/web.md`, `packages/protocol/src/schedules.ts` |
| Agent Team: group chat, plan approval, external agents such as OpenCode | verified, `workshop` | not found under that name in AGH |
| "Approve for me": automatic low-risk approval, the default | verified, `permissions` | AGH has a model reviewer, "auto review" (`docs/guide/security.md`); that they are the same is an inference |
| Super Tools: describe a tool in chat, get an installed UI plugin | verified, `workshop` | AGH plugins |
| Element reference: click a page element, attach it to the prompt | verified, `browser` | not studied |
| Trace view; deliverable links back to the tool call that made it | verified, `projects-search` | `docs/guide/fact-chain.md` |
| MHS: robots and devices | verified, `workshop` | out of scope |
| Unknown outcomes: an unsettled effect is never replayed silently | not in app docs | `docs/develop/state-ownership.md`, `docs/guide/sessions.md` |
| Commands refused in every permission mode | app docs say only that high-risk operations are warned about or stopped | `docs/guide/security.md` |
| Unattended-turn rules | not in app docs | `docs/guide/headless.md` |
| Webhook triggers | not in app docs | `docs/guide/webhooks.md` |

Omitted as table stakes: MCP, skills, projects, model picker, custom
providers, memory editor, question cards, conversation search.

## 3. Mechanics (AGH, all verified by reading)

### 3.1 Scheduled tasks

Sources: `packages/protocol/src/schedules.ts`,
`packages/base/src/schedule-cron.ts`,
`packages/daemon-foundation/src/jobs/scheduler.ts`, `docs/guide/web.md`,
`docs/guide/security.md`, `docs/reference/cli.md`,
`docs/reference/default-tools.md`.

**Record.** `id` (`sched_` + 16 hex), `title` (1-120), `prompt` (1-16000),
`selector`, `target`, optional `origin` session, `status`
(`active|paused|archived|ended`), `nextRunAt` (ms or null), `revision`, `runs`
(at most 20 in the view).

**Selector**, exactly one of: `after_seconds` (create only), `at`,
`every_seconds` (60 to 31622400), `daily {time,timeZone}`,
`weekly {time,timeZone,weekdays}`, `cron {expr,timeZone?}`.

**Target.** `session` sends the prompt to an existing session, starting a turn
or joining the running one. `new-session` opens a fresh session in `cwd` per
run. Both take `unattendedApproval: notify|refuse`.

**Run outcome.** `running`, `waiting_approval`, `needs_attention`, `ran`,
`delivered` (joined a running turn), `failed` with a stable `reason`
(`workspace_missing`, `model_missing`, `start_failed`, `interrupted`, ...).

**Failure behaviour.**

- A repeating task missed while the machine was off runs once, not once per
  missed slot.
- A new-session run interrupted after dispatch is never restarted, since it may
  already have sent its prompt. It is `failed/interrupted`, and a repeating task
  moves on. Work not yet dispatched is retried.
- `every` is anchored, so it does not drift. Cron search is bounded to 366 days.
- While one occurrence waits for approval, the next is flagged in history
  instead of parking another session.
- Changing prompt, schedule or target mid-run returns `schedule_conflict`.

**Unattended approval.** `notify` (default) parks the run for a person to answer
later. An expired approval is a failure, never "ran". `refuse` denies at once
and hides tools that need a person.

**Surfaces.** `agh schedules add|edit|list|show|pause|resume|run|archive`;
`/loop 30m PROMPT` and `/schedule ...`, which show a card and create nothing
until confirmed; agent tools `schedule_create|list|update|delete`.

### 3.2 Task Experience (`/refine`)

Source: `docs/guide/refinement.md`, `docs/guide/memory.md`.

Off by default. AGH states that it has **not been shown to improve results**.

- **Start.** `/refine [focus]` (focus up to 512 characters), `--workspace` or
  `--user`; the model's `harness_refine` tool; or, in automatic mode, after a
  model-written compaction or when one tool fails twice with the same
  normalised error.
- **Limits.** 120 s between automatic reviews; 40 per session; 524,288 review
  tokens per session; 60 s per review, 90 s if manual. Reads the last 5 turns,
  about 24,000 tokens; answers up to 4,096.
- **Output.** At most 5 edits of up to 2,000 characters. Kinds: prompt, memory,
  skill, subagent. An edit citing evidence the review was not shown is dropped.
- **Apply.** Planned in the background, applied only between turns.
- **Delivery.** Conversation notes marked untrusted; the system prompt is
  unchanged. At most the 3 most relevant entries per kind.
- **Persistence.** Paragraphs in `MEMORY.md` between
  `<!-- refinement:ID -->` markers, or an instructions-only
  `.agh/skills/<name>/SKILL.md`.
- **Expiry.** 30 days. An unconfirmed paragraph is hidden and an unconfirmed
  skill switched off; neither is deleted.
- **A person wins.** Deleting or withdrawing a lesson blocks automatic saves of
  the same content. Text a person edited is not overwritten; a clash with a
  person's skill becomes a draft.
- **Known weakness, by their own account.** Hostile tool output can influence a
  lesson. Checks cover structure and secret-like text, not truth.

### 3.3 Unknown outcomes

Sources: `docs/develop/state-ownership.md` (row A4), `docs/guide/sessions.md`.

An effect is recorded before dispatch and settled by a second event. If the
process dies in between, the effect stays *unknown*: it goes to a person for
reconciliation and is not replayed automatically. In an unattended turn the
unknown outcome is given to the model and the turn continues. AGH does not claim
exactly-once effects on external systems.

### 3.4 Hard-blocked commands

Source: `docs/guide/security.md`,
`packages/core-common/src/command-table/hard-block.ts`.

Four rules apply in every mode, including full access, and no grant lifts them:
`rm-root-or-home`, `fork-bomb`, `block-device-write`, `disk-erase`. The error is
`POLICY_HARD_BLOCKED`. The check follows launchers (`sudo`, `env`, `xargs`),
chains, pipelines and up to three nested shells. Each rule carries must-match and
must-not-match examples checked at load. A parse failure alone does not block.
Its authors call it text policy, not a sandbox.

### 3.5 Unattended turns

Source: `docs/guide/headless.md`.

- Tools that need a person are not offered.
- If the turn is about to finish while background jobs it started still run, the
  model is shown them **once**. It stops what is not needed; nothing is killed
  automatically.
- Exit codes: 0 completed, 1 error, 2 usage, 3 parked, 4 blocked or budget,
  5 step limit, 124 timeout, 130/143/129 signals.

### 3.6 Webhook triggers

Source: `docs/guide/webhooks.md`. Off by default. GitHub HMAC or generic
HMAC/bearer; replay window 300 s; deduplication up to 10,000 ids, refusing new
events when full. Payload fields are inserted as fenced untrusted text and never
change permissions. An interrupted admission is `unknown` and not retried.

## 4. Gaps

| Feature | OnlyBash today | Verdict |
| --- | --- | --- |
| Scheduled prompts | No schedule route, tool or command in `docs/reference.md`; the tickers in `internal/server` are housekeeping. `spawnHere` (`internal/server/spawner.go:103`) already starts a session with a claim, folder, model and mode | **Gap** |
| Trace of an interrupted tool call | The assistant message is appended in memory (`internal/runtime/loop.go:456`), tools run, then the transcript is saved (`loop.go:602`). A crash in between leaves neither call nor result on disk. `tool.start` is emitted first (`loop.go:1417`), but restore only fails the task with a generic error (`internal/store/memory_persist.go:69`, `:196`) | **Gap**, reproduced with a SIGKILL test (PRD-062); a graceful stop keeps both |
| Reviewed lessons | `auto_memory` replaces one 8 KiB document (`internal/runtime/tools_memory.go:72`, `internal/memory/memory.go:20`); no evidence, expiry or memory of rejection | **Partial** |
| Command floor in bypass | Bypass returns before the sensitive-command check (`internal/runtime/permissions.go:195`); an explicit deny rule still applies (`:192`). The patterns (`internal/runtime/tools.go:433`) act in other modes only | **Gap** |
| Notice of shells still running at the end | Before finishing, the loop reports shells that have *ended* (`loop.go:458-465`) and waits for agents (`:466`), not shells still running | **Gap** |
| Remaining budget shown to the model | Shipped: `internal/runtime/prompt.go:292`, delivered as a reminder by `turn_context.go` | None |
| Refuse when nobody can answer | Shipped as `dontAsk` (`internal/core/types.go:187`) | None |
| Webhook triggers | None found; `POST /v1/agents/{id}/tasks` exists for callers holding a token | Gap, low priority |
| Model reviewer for approvals | `auto` uses patterns, not a model (`permissions.go:233-249`) | Gap, see rejected |
| Goal continuation | Shipped: `/goal`, `/goal-max` | None |

## 5. Ranked candidates

### 1. Scheduled prompts (L; M without the agent tool)

**Value.** Nightly checks, "look at this again in 30 minutes", weekly reports.
This is the largest capability here that OnlyBash lacks.

**Fit.** It decides *when* a prompt is sent, never how the work is done. Nothing
exists until a person creates it.

**Design.**

- `Schedule` record and `ScheduleStore` (memory, file, Postgres) with the
  selector, target and outcome fields of 3.1.
- One scheduler goroutine in `internal/server` with an injected clock. Before
  dispatch, claim `schedule:<id>:<slot>` with `ClaimIdempotency`. New-session
  runs go through `spawnHere`; existing-session runs through
  `startMessageTurn`.
- `unattended: refuse` maps to `dontAsk`; `notify` leaves the approval pending
  in the hub.
- `onlybash schedule add|list|show|pause|resume|run|rm`, `/schedule`, and
  `/v1/schedules`. Add an agent tool later, with creation always asking a
  person, or a run could schedule its own successors.

**Files.** `internal/core`, `internal/store`, `internal/server/scheduler.go`,
`internal/api`, `internal/client`, `cmd/onlybash`, `internal/tui`, docs.

**Risks.**

- The daemon exits after 60 idle minutes (`cmd/onlybash/server.go:209`). It must
  stay up while a schedule is active, and nothing restarts it after a reboot.
  Say so plainly, or offer a service unit separately.
- Repeated cost. Require a per-run budget or show clearly that there is none.
- Time-zone and daylight-saving errors.
- Waiting for an answer has no timeout today
  (`internal/server/executor.go:941`), so `notify` needs an expiry.

**Tests.** Fake clock and scripted provider: missed slots collapse to one, crash
before and after dispatch, daylight-saving changes, two schedulers racing for one
slot, idle exit with and without schedules.

### 2. Tell the model about interrupted tool calls (S-M)

**Value.** After a crash, a resumed conversation can repeat a `git push`,
migration or deploy because its transcript never mentions the first attempt.

**Fit.** It reports a fact and leaves the decision to the model.

**Design.** On restore, find `tool.start` events with no `tool.end` for the
interrupted task. Queue one notice for the session's next turn: the tool, a
bounded command preview, the start time, and that the outcome is unknown and
should be checked before repeating it. Queue calls that *finished* but whose
results were lost as well, using the `tool.end` summary. Do not rebuild task
state from the transcript, and do not replay anything.

An alternative is saving the transcript before running tools. That needs
synthetic results on load, because providers reject unanswered tool calls.

**Files.** `internal/store/memory_persist.go`, `internal/server`, possibly
`internal/runtime/shells.go` (notices are in memory today).

**Risks.** `tool.start` is stored before the tool runs, so a killed process keeps
it; the log is not fsynced, so power loss may not. Postgres does not use the
file restore path. Previews can contain secrets, though the events already do.

**Tests.** Stop between start and end with a blocking fake tool, reopen the
store, and assert one notice, delivered once. Reproduced; results in PRD-062.

### 3. `/refine`: reviewed, expiring lessons (M)

**Value.** Fewer repeated corrections across sessions, with a way to say no that
sticks.

**Fit.** Ship **manual only**. No automatic review, no compaction hook.

**Design.** `/refine [focus]` makes one side call over a bounded transcript tail,
like `CheckGoal` (`internal/runtime/goal.go:32`), and returns up to 5 proposed
notes, each citing entries. The host drops invalid citations and secret-like
text, then shows a diff. Accepted notes go into the existing `MEMORY.md` between
markers; a sidecar holds the review date and hashes of rejected content. Expired
notes are left out by `autoMemoryPrompt` but stay in the file.

**Files.** `internal/runtime/refine.go`, `internal/memory`, `internal/api`,
`internal/client`, `internal/tui`.

**Risks.** Prompt injection made durable; the review diff is the control. The
8 KiB limit. No evidence of benefit, even from AGH. Markers must survive
`auto_memory`, which replaces the whole document.

**Tests.** Scripted provider: bad citations, oversize edits, rejected content
proposed again, expiry with a fake clock, a concurrent edit.

### 4. A small command floor in bypass mode (S)

**Value.** Stops the few commands that destroy a machine, in the mode where
nothing else asks.

**Fit.** A limit in the approval layer, not a workflow.

**Design.** Check before the bypass return in `permit`. Cover only recursive
deletion of `/` or the home directory, raw block-device writes, `mkfs` on a
device, and fork bombs. Do **not** reuse `destructivePatterns`: it matches any
`rm -rf` and any `sudo`.

**Risks.** It departs from "bypass runs everything", so **the owner should
decide**. It is easy to evade and must not be described as a sandbox. False
positives, such as a command that only prints the text.

**Tests.** Table of must-block and must-allow commands, plus a fuzz test.

### 5. Mention shells still running when an unattended run ends (S)

**Value.** Avoids forgotten dev servers and watchers after `-p` runs and, later,
scheduled ones.

**Fit.** One factual notice, only for shells this task started, at most once.
The model may leave them running.

**Design.** Beside the existing notice checks near `loop.go:458`, when nobody is
watching. Interactive sessions are unchanged.

**Risks.** One extra model turn. What happens to such shells after `-p` exits
was not checked and should be settled first.

**Tests.** Fake shell registry: one notice, none in interactive runs, none for
another task's shells.

**Suggested order:** 2, 5, then 1. Candidate 3 is independent; 4 waits for the
owner.

### Rejected

| Feature | Reason |
| --- | --- |
| Agent Team | Prescribes plan, assign and supervise. `task`, `spawn_session` and `/goal-max` cover the useful part, and bash can already run other agents' CLIs |
| Automatic reviews and auto-installed skills | Hidden spend and durable injection, with no shown benefit |
| Webhook triggers | Adds an inbound network surface. Revisit after schedules, which would supply the run history |
| Model reviewer for approvals | Extra cost and latency per risky call; AGH falls back to a person on any doubt. Worth its own study, not a copy |
| Unexpected-stop check | A second model pushes the first to continue; `/goal` is the explicit form |
| `run_code` and staged `workflow` tools | Conflicts with one `bash` tool; stages prescribe a workflow |
| Super Tools, element reference, built-in browser | Need a graphical app |
| MHS devices, Sys1 decision model | Outside a coding agent's scope |
| Plugin generations pinned per session | Solves a problem OnlyBash's single binary does not have |

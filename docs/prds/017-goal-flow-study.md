# PRD-017: `/goal-flow` — study of agenthicc's goal_flow and map for OnlyBash

Status: proposed · Depends on: — · Enables: 018–027

## Question

agenthicc's hallmark workflow, `goal_flow`
(`/root/python_projects/agenthicc/src/agenthicc/workflows/goal_flow/runner.py`,
2,758 lines), turns one intent into a clarified, ordered, **dynamic** list of
goals, then implements and verifies each goal in turn until every goal has a
terminal disposition, and finishes with a summary. The owner wants it in
OnlyBash as `/goal-flow`. This study records how goal_flow works (its DAG,
its tool-based phase transitions, the CRUD of its goal list, its phase
controls, checkpoints, attempt budgets and surfaces), what OnlyBash has at
v0.8.114, the gaps, and the PRDs that close them.

## How agenthicc's goal_flow works

### The DAG

```
            complete_clarification(notes)        finalize_goals(goals)
 CLARIFY ───────────────────────────────▶ DECIDE_GOALS ─────────────────────▶ IMPLEMENT_GOAL ◀──────────┐
                                                                              │   goal_implemented(     │
                                                                              │   summary, files)       │ verify_goal(false, evidence)
                                                                              ▼                         │ (same goal, unbounded)
                                                                          VERIFY_GOAL ──────────────────┘
                                                                              │ verify_goal(true, evidence)
                                                     next schedulable goal ◀──┤ (goal → VERIFIED, durable boundary)
                                                     (→ IMPLEMENT_GOAL)       │ no schedulable goal left
                                                                              ▼
                                                    complete_workflow(     SUMMARIZE
                                                    summary, files)           │
                                                                              ▼
                                                                          COMPLETE

 Any phase that exhausts its attempts ─▶ ask the person: Keep trying (same phase, fresh budget, ≤3×)
                                                         Skip this goal (implement/verify only)
                                                         Stop and save ─▶ FAILED (paused, resumable)
 An active-phase control (postpone/skip/delete) ─▶ applied at the safe boundary ─▶ next goal or SUMMARIZE
```

`GoalState` = `CLARIFY, DECIDE_GOALS, IMPLEMENT_GOAL, VERIFY_GOAL, SUMMARIZE,
COMPLETE, FAILED`; the last two are terminal. The declarative `PhaseSpec`
list (clarify 10 turns → decide_goals 6 → implement_goal 25, mode `Yolo` →
verify_goal 12 → summarize 4) is metadata for the registry and the phase
counter; the runner's explicit state machine is what executes.

### Transitions happen only through tools

Each phase gets a fresh `asyncio.Event` and a phase-local tool closure that
sets it. After the phase's turn the runner checks `event.is_set()`; it never
parses the model's prose ("prose such as 'done' never advances the
workflow"). Every transition tool validates its arguments and answers a
structured error with a `fix` hint instead of advancing:

| Phase | Transition tool | Validation |
| --- | --- | --- |
| CLARIFY | `complete_clarification(notes)` | non-empty |
| DECIDE_GOALS | `finalize_goals(goals: [str \| {text\|goal\|description}])` | array, ≥1 non-empty item, malformed items named by index |
| IMPLEMENT_GOAL | `goal_implemented(summary, files[])` | summary 1..16,384 chars; ≤256 paths of ≤1,024 chars |
| VERIFY_GOAL | `verify_goal(satisfied, evidence)` | evidence 1..16,384 chars |
| SUMMARIZE | `complete_workflow(summary, files[])` | as above, and refused with `error_code: conflict, reason: pending_goals` while any goal is unresolved |

Clarification uses the session's existing `ask_user` tool; the stable
`CACHE_CONTRACT` tells the model to ask instead of guessing.

### The goal list and its CRUD

Goals are `GoalRecord`s with an opaque stable id (`uuid4().hex`, shown to the
model as `phase_id`), text, status, attempts, implementation summary,
verification evidence, files, `created_revision`, `created_phase` and an
optional pending `control_request`. Position is not identity: inserts move a
record while its evidence stays attached.

Statuses: `pending, active, postponed` (unresolved) and `verified, skipped,
deleted` (terminal). Exactly one record is `active`.

| Operation | Tool / path | Phase | Effect |
| --- | --- | --- | --- |
| Create (initial) | `finalize_goals` | DECIDE_GOALS | replaces the list with fresh ids, revision 0 |
| Create (discovered) | `append_goal(goal)`, `insert_goal(index, goal)` | IMPLEMENT/VERIFY | new `pending` record; **not** a transition: the current goal continues |
| Read | ordered list in every implement/verify prompt: `N. [phase_id=…] [status] text`; progress line `goals: 3 verified, 1 active, 2 pending` | all | — |
| Update (order) | `bring_forward_phase(phase_id, reason)` | IMPLEMENT/VERIFY | moves a pending/postponed record before the first pending one |
| Update (status) | `postpone_phase`, `skip_phase` | IMPLEMENT/VERIFY | `postponed` / `skipped` |
| Delete | `delete_phase(phase_id, reason)` | IMPLEMENT/VERIFY | logical: `deleted`, history kept |

Every mutation is serialised by one lock, validated (phase, text, limits:
≤1,000 goals, ≤4,096 chars, reason ≤2,048), bumps `goal_list_revision`,
appends a bounded receipt (`revision, operation, goal_id, index, phase,
active_goal_id, previous_status, new_status, reason`, last 128 kept),
checkpoints, and is rolled back from a snapshot if the checkpoint fails or
the run claim is lost. Rejections carry `error_code` (`goal_text_empty`,
`goal_index_invalid`, `goal_list_limit_reached`, `phase_id_unknown`,
`phase_control_no_alternative`, `phase_control_already_requested`, …), are
journalled as `phase_control_rejected`, and are capped at 512 chars.

### Phase controls and the safe boundary

A control of a **non-active** goal applies at once. A control of the
**active** goal (postpone/skip/delete; bring-forward of the active goal is
refused) is written as `control_request` on the record and checkpointed
*before* the tool returns; the tool also sets the phase event, so the turn
ends. The runner then applies it exactly once (`_finalize_active_control`),
picks the next schedulable goal (first `pending` in list order; a
`postponed` goal is promoted only when no `pending` remains) or SUMMARIZE,
and checkpoints. A crash between request and finalisation is recovered at the
next phase entry. Postponing the only unresolved goal is refused. Repeating
the same control is idempotent (`idempotent: true`).

### Durability

- Phase entry checkpoints (`update_phase` persists the typed context).
- A verified goal is the strongest boundary: the cursor moves to the next
  goal *before* the save, so a resume never repeats a verified goal's side
  effects (`_checkpoint_completed_goal`).
- The checkpoint codec (`goal_list_version: 3`) decodes strictly: duplicate
  ids, unknown statuses, a terminal/postponed active goal, more than one
  pending control, receipts with non-increasing revisions or unknown ids are
  rejected, not repaired. Older payloads (parallel arrays) migrate with
  deterministic `legacy-<i>-<sha>` ids.
- A run claim (owner id) guards against two writers.

### Attempts and giving up (PRD-275 there)

`PhaseAttempts` separates **idle** attempts (the turn ran no tool: the model
forgot the transition tool; default 5, max 20) from **working** attempts
(tools ran and the turn hit its limit; 3× the idle budget). Retries open
with a reminder ("You have not called goal_implemented(summary, files)…" or
"Continue the work…") and a `⟳ implement: retry 2 of 5` notice. On
exhaustion an interactive session is asked *Keep trying / Skip this goal /
Stop and save the run* (≤3 continues per goal and phase); headless and
background runs stop. Failure records `fail_reason` with the progress line;
the run is paused and resumable.

### Surfaces

- `/workflow goal_flow` in the TUI; `agenthicc --goal "…"` (same operation),
  `--detach`, `--priority`, `--json`; `runs list/show/cancel/resume`,
  `attach --run`, `/detach`.
- Transcript rows: `◆ Plan updated · goal 16 of 16, added at the end ⎿ the
  current goal continues`; `⎿ Postponed phase <id> at safe boundary`;
  `⎿ Skipped phase <id> → skipped; checkpointed`; `⎿ Phase control rejected
  skip <id> (phase_id_unknown)`.
- Status line: workflow, phase, `attempt 4 of 5`; pause reason.
- Settings `[workflows.goal_flow]`: a model per phase, the limits above,
  `max_phase_attempts`.

## What OnlyBash has (v0.8.114)

| Capability | Where | Relation to goal-flow |
| --- | --- | --- |
| `/goal <condition>`: after each turn the server judges the condition (`POST /v1/sessions/{id}/goal/check`) and the TUI submits a continuation | `tui/goal.go`, `tui/goal_shared.go`, `runtime/goal.go`, `core.SessionGoal` | one condition, judged by a model, driven by a client; no phases, no list |
| `todo_write`: the model's own checklist, rendered as todo rows | `runtime/tools_todo.go`, `tui/todo_rows.go` | model-editable working memory, not operational state |
| `exit_plan_mode`: plan mode → approval → acceptEdits/manual | `runtime/tools_plan.go` | precedent for a tool that changes run state after a question |
| `ask_user_question` with options | `runtime/tools_ask.go`, `tui/questions.go` | what CLARIFY and give-up questions use |
| `structured_output` / `finish`: tools that end a turn | `runtime/loop.go:509-524` | precedent for "a tool call, not prose, ends the turn" |
| Per-task metadata (`append_system_prompt`, `tools`, `effort`, …) | `runtime/loop.go:650-656`, `runtime/tools.go` | how a phase can scope its prompt and tools |
| Session transcript shared by every task of a session | `runtime/workspace.go`, `server/conversation.go` | gives "shared memory" across phases for free |
| Task state machine, CAS, checkpoints, events, SSE | `core`, `store`, `api` | durability and audit substrate |
| Background sessions, agents hub, attach, control socket | `cmd/onlybash`, `tui/agents_hub.go`, `ctlsock` | where a long run lives when the TUI goes away |

## Gaps

1. **G1 — no workflow substrate.** Nothing runs a sequence of phases on a
   session, scopes tools per phase, or advances only on a tool call.
2. **G2 — no goal-flow state machine or transition tools.**
3. **G3 — no durable goal list** with stable ids, statuses, revisions and
   receipts; `todo_write` is working memory by design.
4. **G4 — no runtime phase controls** (postpone/skip/bring-forward/delete)
   or safe-boundary application.
5. **G5 — no workflow persistence or resume**: a daemon restart mid-run
   loses the run; there is no single-owner claim.
6. **G6 — no attempt budget** that tells a forgetful model from a busy one,
   and no give-up question.
7. **G7 — no API, events or protocol** for workflow runs.
8. **G8 — no TUI surface**: command, status line, goal list sheet, rows.
9. **G9 — no CLI, print-mode, background or settings surface.**
10. **G10 — no proof**: scripted provider scenarios, crash tests, live run.

## The philosophy question

`AGENTS.md` says: *never prescribe workflow in the runtime*. goal-flow **is**
a workflow. It is acceptable here because:

* it is **opt-in per run**: nothing changes unless the person types
  `/goal-flow` (or `--goal-flow`); an ordinary prompt never sees a phase
  tool or phase prompt;
* it lives **above** the runtime, in a new `internal/workflow` package driven
  by `internal/server`, not in `runtime/loop.go` or the base system prompt.
  The runtime gains only two generic, workflow-agnostic hooks (018): per-task
  extra tools and "this tool ends the turn";
* within a phase the model still owns strategy: which files, which commands,
  which tests, when to ask, when to add a goal. The driver only owns *which
  phase is next*, and it moves only when the model says so through a tool;
* limits stay in budgets, approvals and the permission mode. A phase may
  **narrow** the permission mode (CLARIFY and DECIDE_GOALS run in `plan`),
  never widen it (agenthicc's `mode="Yolo"` for implement is **not** copied).

## PRD map

| PRD | Wave | Scope | Gaps | Depends on |
| --- | --- | --- | --- | --- |
| [018](018-workflow-driver-substrate.md) | 1 | `internal/workflow` driver; runtime hooks: per-task tools, turn-ending tools; phases as tasks on one session | G1 | — |
| [019](019-goal-flow-state-machine-and-transition-tools.md) | 1 | States, DAG, the five transition tools, phase prompts, per-phase mode/turns/model | G2 | 018 |
| [020](020-goal-list-model-and-crud.md) | 1 | `GoalRecord`, statuses, revisions, receipts, limits; `append_goal`/`insert_goal`/`list_goals`; person-side CRUD | G3 | 019 |
| [021](021-runtime-phase-controls.md) | 2 | `postpone/skip/bring_forward/delete_phase`, scheduling, safe-boundary requests | G4 | 020 |
| [022](022-workflow-persistence-and-resume.md) | 2 | `WorkflowStore` (memory, file, Postgres), CAS, owner lease, boundaries, strict codec, resume | G5 | 019, 020 |
| [023](023-phase-attempts-and-give-up.md) | 2 | Idle vs working attempts, reminders, give-up question, pause/resume/cancel, budgets | G6 | 019 |
| [024](024-goal-flow-api-events-protocol.md) | 3 | `/v1/sessions/{id}/workflows…` routes, `workflow.*`/`goal.*` events, client methods | G7 | 019–023 |
| [025](025-goal-flow-tui.md) | 3 | `/goal-flow` command, status line, Goals sheet, transcript rows, person CRUD, Esc | G8 | 024 |
| [026](026-goal-flow-cli-background-settings.md) | 4 | `--goal-flow`, `-p`, `--bg`, `onlybash goal-flow …`, hub, `goalFlow` settings | G9 | 024 |
| [027](027-goal-flow-verification.md) | 1–4 | Scripted provider, transition/codec/crash tests, e2e scenarios, live tmux run, gates | G10 | all |

### Waves

| Wave | Theme | PRDs (in order) | Exit criterion |
| --- | --- | --- | --- |
| 1 | Core loop, hidden behind `ONLYBASH_EXPERIMENTAL_GOAL_FLOW` | 018 → 019 → 020 | scripted provider runs the whole DAG using the memory store; ordinary prompts byte-identical (027 S1–S3, S14) |
| 2 | Safe to leave running | 022 → 021 → 023 | crash matrix, one owner, controls, attempts and give-up (S4–S6, S9–S11) |
| 3 | Usable by people | 024 → 025 | API, events, TUI; the flag is removed; live tmux run (S7, S8, S13) |
| 4 | Everywhere else | 026 | CLI, print mode, background, settings (S12, S15); closing live run beside agenthicc |

027 is not a wave: its tests land with the PRD they prove, and a live run
closes waves 3 and 4. Each wave is merged into `dev` and released before the
next starts.

The live progress of each wave and each PRD's implementation is tracked in [`README.md`](README.md#progress-tracker--goal-flow) (one table for waves, one for PRDs); update it with every implementation PR.

## Principles that hold for every PRD

* **Transitions only through tools.** The driver never reads assistant text
  to decide a phase. A turn that ends without the phase's transition tool is
  an attempt, not a transition.
* **Operational state is not working memory.** The goal list, cursor,
  receipts and run state live in the store, never in `transcript.json` or
  `todos.json`, and are never rebuilt from either. The model sees them only
  as dynamic prompt text.
* **Stable ids, not positions.** Every tool that names a goal takes its id.
* **Validate, then commit atomically, then announce.** Snapshot → mutate →
  persist (CAS on revision) → event; a failed persist restores the snapshot.
* **Narrow, never widen.** Permission mode, budgets and tools of a phase are
  at most those of the session.
* **No regression for ordinary prompts.** With no workflow run on the
  session, tool lists, prompts and events are byte-identical to today.
* **Bounded everything.** Goal count, text sizes, receipts, reasons, attempt
  counts and event payloads have caps with settings to lower them.

## Naming

`/goal` (the existing condition loop, Claude Code's) and `/goal-flow` (this
series) are distinct and can coexist: a session runs at most one workflow
run, and `/goal` is refused while a goal-flow run is active on the session
(025). In code the run is a *workflow run* (`wfr_` id) of workflow
`goal_flow`; goals are `gol_` ids.

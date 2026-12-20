# PRD-019: goal-flow state machine and tool-based phase transitions

Status: implemented (wave 1, experimental) · Wave 1 · Depends on: 018 · Enables: 020–027

## Problem

018 gives OnlyBash phases and turn-ending tools; nothing yet defines
goal-flow's states, its DAG, the tools that move between them, or what each
phase is told. agenthicc's design (017) is the reference: five working
states, two terminal ones, and exactly one way out of each working state — a
successful call to that phase's transition tool.

## Goal

`internal/workflow/goalflow` implements `workflow.Workflow` for `goal_flow`
with agenthicc's DAG, tool contracts and validation, adapted to OnlyBash's
conventions (snake_case JSON, `ok`/`error` results, narrowing permission
modes, no prescribed strategy inside a phase).

## Non-goals

Goal mutations and phase controls (020, 021), persistence (022), attempt
budgets and give-up (023). They plug into the hooks defined here.

## Design

### 1. States and DAG

```go
type State string
const (
    Clarify       State = "clarify"
    DecideGoals   State = "decide_goals"
    ImplementGoal State = "implement_goal"
    VerifyGoal    State = "verify_goal"
    Summarize     State = "summarize"
    Complete      State = "complete" // terminal
    Failed        State = "failed"   // terminal for the state machine; the run is paused and resumable (018, 023)
)
```

Legal edges, validated by `goalflow.State.TransitionTo` (the single source of
truth, like `core.TaskState.TransitionTo`):

| From | To | Cause |
| --- | --- | --- |
| clarify | decide_goals | `complete_clarification` succeeded |
| decide_goals | implement_goal | `finalize_goals` succeeded |
| implement_goal | verify_goal | `goal_implemented` succeeded |
| verify_goal | implement_goal (same goal) | `verify_goal(satisfied=false)` |
| verify_goal | implement_goal (next goal) | `verify_goal(satisfied=true)` and a schedulable goal remains |
| verify_goal | summarize | `verify_goal(satisfied=true)` and no schedulable goal remains |
| implement_goal, verify_goal | implement_goal (next) / summarize | an active-goal control finalised at the safe boundary (021) |
| summarize | complete | `complete_workflow` succeeded |
| any working state | failed | attempts exhausted and the person (or no one) chose stop (023) |
| any working state | same state | attempt without transition (023) |

`--skip-clarify` (026) starts at `decide_goals` with empty notes. A
`/goal-flow` started with an explicit goal list (025, `--goals-file`) starts
at `implement_goal`, as if `finalize_goals` had been called with it.

### 2. Phase specifications

| Phase | Mode (narrowed, 018) | `max_turns` | Turn tools |
| --- | --- | --- | --- |
| clarify | `plan` | 10 | `complete_clarification` (+ `ask_user_question` from the session) |
| decide_goals | `plan` | 6 | `finalize_goals` |
| implement_goal | session mode | 25 | `goal_implemented`, mutations (020), controls (021) |
| verify_goal | session mode | 12 | `verify_goal`, mutations (020), controls (021) |
| summarize | `plan` | 4 | `complete_workflow` |

**Updated 2026-12-20:** the per-phase `max_turns` column is superseded —
phases impose no turn cap and inherit the agent/task execution limits
unchanged (settings `goalFlow` from 026 remain proposed/unimplemented). `plan` keeps CLARIFY,
DECIDE_GOALS and SUMMARIZE read-only without a new mechanism: the existing
plan-mode gate refuses edits and sensitive commands. Implementation runs in
whatever mode the person chose for the session (manual asks for each edit;
acceptEdits/auto/bypass behave as they do for any prompt).

### 3. Transition tools

All are `TurnTool`s with `EndsTurn: true`, `Pinned: true`, schemas with
`additionalProperties: false`, and results in the usual shape. A rejection
is `isError` with `error`, `error_code` and `fix`, and does **not** end the
turn, so the model can correct itself in the same turn.

```text
complete_clarification(notes: string)
  notes: summary of the questions asked and the answers received; may say
         "no questions were needed" (the intent was already unambiguous).
  rejects: notes_empty
  records: clarification_notes
  message: "Clarification recorded. The goal-decision phase starts next."

finalize_goals(goals: array of string | {text|goal|description: string}, 1..max_goals)
  rejects: goals_not_array, goal_item_invalid (lists indexes),
           goals_empty, goal_text_too_long, goal_list_limit_reached
  records: the initial goal list (020 initialise: fresh gol_ ids, revision 0)
  message: "N goals recorded. Implementation starts with goal 1."

goal_implemented(summary: string, files: string[])
  summary 1..16384 chars; files ≤256 paths, each ≤1024 chars, blanks dropped
  rejects: summary_empty, summary_too_long, files_invalid
  records on the active goal: attempts+1, implementation_summary, files
  message: "Implementation recorded. Verification starts next."

verify_goal(satisfied: boolean, evidence: string)
  evidence 1..16384 chars
  rejects: evidence_empty, evidence_too_long
  records on the active goal: verification_evidence; satisfied → status
          verified (the durable boundary, 022) and cursor to the next goal
  message: "Verdict recorded."

complete_workflow(summary: string, files: string[])
  rejects as goal_implemented, and pending_goals (conflict) while any goal
          is unresolved
  records: summary, files_affected
  message: "Workflow complete."
```

Rules shared by every transition tool:

* **One transition per phase task.** Once a transition is recorded, a
  second call in the same task answers `transition_already_recorded`
  (agenthicc's `record_phase_transition` guard).
* **Phase-bound.** A transition tool is offered only in its phase. Calls are
  also checked against the run's current state, so a stale tool after a
  person's intervening prompt (018 §3) cannot move the wrong phase.
* **The driver reads only what the tool recorded.** `After` receives the
  recorded transition (or none) and the task outcome; assistant text is
  never parsed.
* **Files are claims, not proof.** `files` are recorded as the model's
  statement; 025 shows them; nothing trusts them for security.

### 4. Phase prompts

Phase prompts are data in `internal/workflow/goalflow/prompts.go`, listed
in `docs/prompts.md`, and travel in `append_system_prompt` (018). Two parts:

1. **Stable contract** (identical for every phase, first, cache-friendly):
   the run's intent; "a phase changes only when its transition tool
   succeeds; text such as 'done' never does"; "ask with
   ask_user_question when required information is missing or ambiguous; do
   not guess over a material ambiguity"; the goal-list and phase-control
   policy (020, 021); "work within the session's folder, permissions and
   tools".
2. **Phase part** (dynamic), opening with the marker line
   `[goal-flow phase: <state>]` (tests and logs key on it): which phase, its transition tool, and what the
   phase is for, in agenthicc's wording adapted:
   - clarify: ask as many focused questions as needed, then
     `complete_clarification(notes)`;
   - decide_goals: turn the intent and notes into an ordered list of
     concrete, testable goals, then `finalize_goals(goals)`;
   - implement_goal: work toward the current goal; add discovered work with
     `append_goal`/`insert_goal` (no phase change); control phases with the
     four controls by exact id; then `goal_implemented(summary, files)`;
   - verify_goal: check the current goal is actually satisfied — inspect,
     run tests or commands, gather concrete evidence — then
     `verify_goal(satisfied, evidence)`;
   - summarize: a concise summary that distinguishes verified, skipped and
     deleted goals and names every file affected, then
     `complete_workflow(summary, files)`.

Prompts say *what the phase must deliver*, never *how* (no "first run the
tests, then …"), in line with the minimal-harness rule. Each phase's
opening task `Input` carries the dynamic artefacts: the intent (clarify),
the clarification notes (decide), `Goal 3 of 7: <text>`, prior attempts and
the ordered list (implement), the implementation summary and the list
(verify), the dispositions and files (summarize).

### 5. Run context

```go
type Context struct {
    Intent             string
    State              State
    PhaseIteration     int    // increments at every phase entry
    ClarificationNotes string
    Goals              GoalList // 020
    Summary            string
    FilesAffected      []string
    FailReason         string
}
```

The context is the run's operational state; it is persisted by 022 and
never written into `transcript.json`.

## Public surface

The five tool names and schemas above (visible to the model only during a
goal-flow run). `docs/prompts.md` gains the goal-flow prompts.
`docs/api.md` documents `ended_by_tool` on `task.completed`.

## Tests

* Table test over every legal and illegal edge of `TransitionTo`.
* Each tool: valid call records and ends the turn; each rejection code with
  the exact `fix`; second transition in one task refused; tool called in the
  wrong state refused.
* Scripted fake provider (027) drives clarify → decide (3 goals) → three
  implement/verify cycles, one `verify_goal(false)` loop → summarize →
  complete; asserts phase task metadata, modes (`plan` for clarify, decide,
  summarize), and that no assistant text influenced a transition (the
  script's text says "done" in every turn without calling tools and the run
  does not move).
* `complete_workflow` with an unresolved goal → `pending_goals`.

## Risks

* **Small models that never call tools.** 023's reminders and give-up
  question bound the waste; `Pinned` puts the transition tool first.
* **Plan mode blocks a legitimate clarify-time read command.** Plan mode
  already allows read-only commands; anything else is a sign the work
  belongs in implement.

## Implementation notes (wave 1, v0.8.120)

* When attempts run out (five phase tasks without a transition until 023's
  give-up question lands), the run becomes `failed` with reason `gave_up`.
  The context keeps the phase it failed in, plus `fail_reason`, so `Resume`
  starts that phase again with fresh attempts. The DAG allows
  `failed → <working state>` for this.
* Transition tools decode strictly (`arguments_invalid` for unknown fields)
  and reject a stale call with `phase_changed`.

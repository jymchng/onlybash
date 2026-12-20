# PRD-021: Runtime phase controls — postpone, skip, bring forward, delete

Status: implemented (wave 2, experimental) · Wave 2 · Depends on: 020 · Enables: 023, 024, 025

## Problem

A plan decided at the start is wrong somewhere: a goal turns out to be
blocked by another, unnecessary, or impossible here. agenthicc lets the model
change the plan mid-run with four controls addressed by stable id, and
distinguishes a control of a **pending** goal (applied at once, the current
goal continues) from a control of the **active** goal (requested, saved, and
applied at the next safe boundary, so no half-done work is abandoned in the
middle of a tool round). OnlyBash has nothing comparable.

## Goal

The four controls with agenthicc's semantics, idempotency and rejection
codes; deterministic scheduling of the next goal; a durable control request
that survives a crash between request and application.

## Design

### 1. Tools

Offered in `implement_goal` and `verify_goal`. Schema for each:
`{goal_id: string, reason: string}`, both required,
`additionalProperties: false` (no numeric index can be smuggled in).

| Tool | Allowed on | Effect |
| --- | --- | --- |
| `postpone_goal` | pending → postponed; active → request | defer until other eligible goals have run |
| `skip_goal` | pending, postponed → skipped; active → request | not done, not claimed verified |
| `bring_forward_goal` | pending, postponed → pending, moved before the first other pending goal | handle earlier; refused on the active goal |
| `delete_goal` | pending, postponed → deleted; active → request | logical delete, history kept |

(agenthicc names them `*_phase(phase_id, …)`; OnlyBash uses `*_goal(goal_id,
…)` for one vocabulary. The prompt and docs mention the agenthicc names once
for people moving between the tools.)

`EndsTurn` is **dynamic**: the tool ends the turn only when its result has
`control_requested: true` (an active-goal request). `TurnTool.EndsTurnIf`
(018) does this; a plain
`EndsTurn` stays for transitions.

### 2. Decision table

| Status \ op | postpone | skip | bring_forward | delete |
| --- | --- | --- | --- | --- |
| pending | → postponed | → skipped | move first among pending (no-op `idempotent` if already first) | → deleted |
| postponed | ok `idempotent` | → skipped | → pending, moved first | → deleted |
| active | request (refused `no_alternative` if it is the only unresolved goal) | request | refused `active_bring_forward` | request |
| verified/skipped/deleted | refused `terminal` | ok `idempotent` if already skipped/deleted, else refused `terminal` | refused `terminal` | ok `idempotent` if already skipped/deleted, else refused `terminal` |
| active with a request pending | same op: ok `idempotent`; other op: refused `already_requested` | ← | ← | ← |

(The agenthicc code has an unreachable `return reject(… terminal …)` after
the idempotent return for terminal goals; the table above makes the intended
rule explicit: re-skipping a verified goal is refused, not silently
accepted.)

Rejection codes: `phase_control_unavailable_phase`, `goal_id_invalid`,
`goal_id_unknown`, `reason_empty`, `reason_too_long`, `no_alternative`,
`already_requested`, `active_bring_forward`, `terminal`,
`goal_store_unavailable`, `goal_owner_conflict`. Each is a result with
`fix` and an event `goal.control_rejected` (024).

### 3. Active-goal requests and the safe boundary

1. The tool writes `ControlRequest{operation, reason, phase, at}` on the
   active goal through the atomic path (020 §4) and persists it **before**
   returning.
2. It answers `{ok, control_requested: true, disposition:
   "control_requested", message: "Saved. Start no new work; the goal-flow
   applies it when this turn ends."}` and, through `EndsTurnIf`, ends the
   turn after this tool round.
3. The driver's `After` (and, on resume, the next phase entry) calls
   `finalizeActiveControl`: clear the request, set the status
   (postponed/skipped/deleted), pick the next goal (§4) or `summarize`,
   bump the revision, write the receipt, persist, emit
   `goal.plan_mutated` with `next_state`.
4. Exactly once: finalisation is keyed on the request's presence in the
   persisted list; a crash after step 1 finalises on resume, a crash after
   step 3's persist finds no request and does nothing.

A goal that was verified in the same turn (the model called `verify_goal`
before the control) is already terminal: the transition wins, and the
control in the same round is answered `transition_already_recorded`.

### 4. Scheduling

`nextSchedulable(exclude)`:

1. the first `pending` goal in list order, other than `exclude`;
2. else the first `postponed` goal (promoted to `pending`);
3. else none → `summarize`.

List order is the only tie-breaker, so scheduling is deterministic and
reproducible from the persisted list. The same function serves verify
success (019), control finalisation, and the person's controls.

### 5. Person controls

The API/TUI controls (020 §3) run the same decision table with `source:
person`. A person's control of the **active** goal does not wait for the
model: the driver cancels the running phase task at its next safe point
(the runtime's normal cancellation: the current tool finishes, then the run
stops), then finalises as in §3, then schedules. The running turn first
receives an inbox note ("The person skipped this goal: «reason». Stop
working on it.") so its last words are not wasted.

## Public surface

Tools `postpone_goal`, `skip_goal`, `bring_forward_goal`, `delete_goal`;
`TurnTool.EndsTurnIf`; events in 024.

## Tests

* Every cell of the decision table, including idempotent answers and the
  terminal refusals.
* Active request: persisted before the result; turn ends; finalised once;
  crash injected after request (store fault) → resume finalises; crash after
  finalise → resume does nothing; receipt revisions strictly increase.
* `bring_forward` places the goal before the first pending one and never
  before the active goal's position semantics (the active goal stays
  active).
* Postponed promotion only when no pending remains.
* Person skip of the active goal: inbox note delivered, phase task
  cancelled, next goal scheduled, transcript has one result per tool call.

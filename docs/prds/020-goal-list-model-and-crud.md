# PRD-020: The goal list — data model, revisions, receipts and CRUD

Status: implemented (wave 1, experimental) · Wave 1 · Depends on: 019 · Enables: 021, 022, 024, 025

## Problem

goal-flow's value is a goal list that is **durable and dynamic**: decided
once, then extended, reordered and pruned while work proceeds, without ever
losing which evidence belongs to which goal. OnlyBash's only list,
`todo_write`, is model-editable working memory (`runtime/tools_todo.go`): the
model rewrites it whole, it has no ids, no revisions and no audit, and the
repository rules forbid rebuilding operational state from it.

## Goal

A goal list that is operational state: stable ids, a status lifecycle, one
active goal, a monotonically increasing revision, a bounded receipt log, hard
limits, atomic mutations — and a complete CRUD surface for the model (tools)
and for the person (API/TUI, 024/025).

## Non-goals

Phase controls (`postpone/skip/bring_forward/delete`, 021) — they are goal
list updates too, but their safe-boundary semantics need their own PRD.
Storage backends (022).

## Design

### 1. Records

```go
type GoalStatus string
const (
    GoalPending   GoalStatus = "pending"
    GoalActive    GoalStatus = "active"
    GoalPostponed GoalStatus = "postponed"
    GoalVerified  GoalStatus = "verified" // terminal
    GoalSkipped   GoalStatus = "skipped"  // terminal
    GoalDeleted   GoalStatus = "deleted"  // terminal, logical
)

type Goal struct {
    ID                    string     `json:"goal_id"`   // gol_…, never reused
    Text                  string     `json:"text"`
    Status                GoalStatus `json:"status"`
    Attempts              int        `json:"attempts"`  // goal_implemented calls
    ImplementationSummary string     `json:"implementation_summary,omitempty"`
    VerificationEvidence  string     `json:"verification_evidence,omitempty"`
    Files                 []string   `json:"files,omitempty"`
    CreatedRevision       int64      `json:"created_revision"`
    CreatedBy             string     `json:"created_by"` // decide_goals | implement_goal | verify_goal | person
    ControlRequest        *ControlRequest `json:"control_request,omitempty"` // 021
}

type GoalList struct {
    Goals    []Goal           `json:"goals"`     // order = schedule order
    ActiveID string           `json:"active_goal_id,omitempty"`
    Revision int64            `json:"revision"`
    Receipts []MutationReceipt `json:"receipts"` // newest last, bounded
}
```

Invariants, checked by `GoalList.Validate()` after every mutation and on
decode (022):

1. ids are unique and non-empty; text is non-empty and within limits;
2. at most one goal is `active`, and it is `ActiveID`; `ActiveID` never
   names a terminal or postponed goal;
3. at most one `ControlRequest` exists, and only on the active goal;
4. receipts have strictly increasing positive revisions ≤ `Revision` and name
   existing ids;
5. `implement_goal`/`verify_goal` states have an `ActiveID` while any goal is
   unresolved; `summarize`/`complete` have none unresolved.

The model sees ids as `goal_id` (agenthicc's `phase_id`; OnlyBash uses one
name). Positions are 1-based in prompts and UI, 0-based only in
`insert_goal`'s `index`, as agenthicc.

### 2. Model-side CRUD (turn tools, not transitions)

Offered in `implement_goal` and `verify_goal` with `EndsTurn: false`:

| Tool | Schema | Effect |
| --- | --- | --- |
| `append_goal` | `{goal: string}` | new `pending` goal at the end |
| `insert_goal` | `{index: integer ≥0, goal: string}` | new `pending` goal at `index` (0..len) |
| `list_goals` | `{}` | the ordered list with ids, statuses, attempts and the revision — the same text the phase prompt carries, for when the conversation has moved on (compaction, long phases) |

Each mutation answers `{ok, operation, goal_id, index, goal_count, revision,
active_goal_id, active_goal_index, message: "Goal added and saved. Continue
the current goal; the new goal is pending."}`. The prompt policy (019 §4)
says these do **not** change phase and the current goal continues.

Rejections (`isError`, `error_code`, `fix`, each string ≤512 chars):
`goal_mutation_unavailable_phase`, `goal_text_invalid`, `goal_text_empty`,
`goal_text_too_long`, `goal_list_limit_reached`, `goal_index_invalid`,
`goal_store_unavailable`, `goal_owner_conflict` (022). Every rejection is
also an event (`goal.mutation_rejected`, 024) so the person sees a model
fighting the list.

`finalize_goals` (019) is the initial create. Update and delete for the
model are the phase controls (021).

### 3. Person-side CRUD (API/TUI)

The person can change the plan at any time, including while a phase runs:

| Operation | Route (024) | TUI (025) | Rules |
| --- | --- | --- | --- |
| Create | `POST …/goals {text, index?}` | `/goal-flow add [@N] <text>` | as `insert_goal`; `created_by: person` |
| Read | `GET …/goals` | Goals sheet, `/goal-flow goals` | — |
| Update text | `PATCH …/goals/{goal_id} {text}` | `/goal-flow edit <N> <text>` | only `pending`/`postponed` goals; an active goal's text is fixed while its phase runs (edit it after skipping, or add a new goal) |
| Reorder | `POST …/goals/{goal_id}/move {index}` | `/goal-flow move <N> <M>` | only non-terminal goals; the active goal stays active wherever it moves |
| Status | `POST …/goals/{goal_id}/{postpone\|skip\|delete\|bring_forward}` | `/goal-flow skip <N>` … | exactly the 021 semantics, `reason` required |

Every person mutation carries `If-Match: <revision>`; a stale revision is
`409 conflict` with the current revision, so two terminals cannot silently
overwrite each other. A person mutation that the running phase must know
about (its goal was skipped, a goal was added before it) is delivered into
the running turn through the session inbox as a short system note:
"The person changed the goal list (revision 7): added goal 4 «…». Continue
the current goal." — the same path as a typed message, so the model is never
surprised by a list it did not change.

### 4. Atomic mutation path

One function, used by every mutation from any source:

```go
func (r *Run) Mutate(ctx context.Context, src Source, fn func(*GoalList) (*MutationReceipt, error)) (*MutationReceipt, error)
```

1. lock the run (one mutex per run; the driver and API share it);
2. check state (mutations only in `implement_goal`/`verify_goal` for the
   model; any non-terminal state for the person) and owner (022);
3. snapshot; apply `fn`; `Validate()`; on error restore and reject;
4. `Revision++`, append the receipt, trim receipts to the limit;
5. persist with CAS on the previous revision (022); on failure restore the
   snapshot and reject with `goal_store_unavailable`/`goal_owner_conflict`;
6. emit `goal.list_mutated` (024) after the persist, never before.

### 5. Receipts

```go
type MutationReceipt struct {
    Revision       int64  `json:"revision"`
    Operation      string `json:"operation"` // finalize|append|insert|edit|move|postpone|skip|bring_forward|delete|verify
    GoalID         string `json:"goal_id"`
    Index          int    `json:"index"`
    Phase          string `json:"phase"`
    Source         string `json:"source"`   // model | person
    ActiveGoalID   string `json:"active_goal_id,omitempty"`
    PreviousStatus string `json:"previous_status,omitempty"`
    NewStatus      string `json:"new_status,omitempty"`
    Reason         string `json:"reason,omitempty"`
    At             time.Time `json:"at"`
}
```

### 6. Limits (settings `goalFlow.limits`, 026)

| Limit | Default | Ceiling |
| --- | --- | --- |
| goals per run | 1,000 | 10,000 |
| goal text | 4,096 chars | 65,536 |
| summary / evidence | 16,384 chars | 16,384 |
| files per record | 256 × 1,024 chars | same |
| control reason | 2,048 chars | 16,384 |
| receipts kept | 128 | 1,024 |

Inputs over a limit are **rejected, never truncated**, so a goal never
silently changes meaning.

### 7. Rendering for the model

```
Goal list (revision 7):
1. [gol_…a1] [verified] Add the rate limiter middleware
2. [gol_…b2] [active]   Cover the limiter with table tests
3. [gol_…c3] [pending]  Document the limit settings
goals: 1 verified, 1 active, 1 pending
```

Long lists are windowed in prompts (the active goal, 20 before, 20 after,
plus counts); `list_goals` with `{all: true}` returns the whole list, capped
by the tool output budget.

## Public surface

Model tools `append_goal`, `insert_goal`, `list_goals`; types above; person
routes and TUI commands are specified in 024/025.

## Tests

* `Validate()` table over every invariant.
* Each tool's success and each rejection code; index 0 and len accepted,
  -1 and len+1 refused; text at the limit accepted, +1 refused.
* Inserting before the active goal keeps `ActiveID` and the active goal's
  evidence; positions shift, ids do not.
* Persist failure rolls back the list, revision and receipts exactly
  (deep-equal to the snapshot).
* Person `PATCH` with a stale `If-Match` → 409; edit of the active goal →
  refused; person mutation produces the inbox note in a running phase.
* `-race`: concurrent model and person mutations produce a strictly
  increasing revision sequence with no lost update.

# PRD-026: goal-flow from the CLI, print mode, background sessions and settings

Status: proposed · Wave 4 · Depends on: 024 · Enables: 027

## Problem

agenthicc's `--goal "…"` is the same operation as selecting goal_flow and
submitting the intent, with `--detach`, `--json` and `runs list/show/
cancel/resume` for long runs (017). OnlyBash's equivalents — `-p` print mode,
`--bg` background sessions, `onlybash agents`/`attach`, settings files — must
reach goal-flow too, and the workflow's knobs (per-phase models, limits,
attempts) need a home in settings.

## Goal

Start, follow and control goal-flow runs without the TUI; run them in the
background; configure them in settings, with the same names and precedence
as other OnlyBash settings.

## Design

### 1. Flags

| Flag | Effect |
| --- | --- |
| `onlybash --goal-flow "<intent>"` | open the TUI and run `/goal-flow <intent>` on the new session (equivalent, as agenthicc's `--goal`) |
| `--goal-flow-goals <file>` | start with this goal list (one goal per line, `#` comments) at `implement_goal` |
| `--skip-clarify` | start at `decide_goals` |
| `-p --goal-flow "<intent>"` | print mode: run to a terminal state with no person; the give-up question is never asked (023 §4: stop); prints the summary; exit 0 on `complete`, 1 on `failed`, 130 on interrupt |
| `-p --goal-flow … --output-format json` | one result object: `{type:"result", subtype:"goal_flow", workflow_run_id, state, summary, files_affected, goals:[{goal_id,text,status,attempts}], usage}` |
| `-p … --output-format stream-json` | the usual stream plus `workflow.*`/`goal.*` events as `{type:"system", subtype:"workflow", event:{…}}` lines |
| `--bg --goal-flow "<intent>"` | background session; prints the session id, run id and `onlybash attach <id>` |

`--goal-flow` with a plain prompt argument is a usage error. Print mode
CLARIFY: without a person, `ask_user_question` is not offered (as for any
`-p` run), so the prompt says to record assumptions in the notes instead;
`--skip-clarify` is suggested in `--help`.

### 2. Subcommands

```
onlybash goal-flow list [--session ID] [--state running|paused|…] [--json]
onlybash goal-flow show RUN_ID [--json]          # record, goal list, receipts
onlybash goal-flow goals RUN_ID                  # the list only
onlybash goal-flow pause|resume|cancel RUN_ID
onlybash goal-flow add RUN_ID [--at N] TEXT
onlybash goal-flow skip|postpone|delete|first RUN_ID N [--reason TEXT]
onlybash goal-flow logs RUN_ID [-f]              # workflow/goal events (+ phase task rows with --all)
```

All are thin wrappers over the 024 client methods, against the per-user
daemon (or `--api`/remote host per 011). `onlybash agents` lists a `GOAL-FLOW`
column (`implement 3/7`, `paused`, `done`).

### 3. Settings

> **Updated 2026-12-20:** these settings are still proposed and are not read
> by the implementation. Per-phase `maxTurns` is superseded: goal-flow phases
> have no turn cap and use the agent/task execution limits unchanged.

`settings.json` (user, project, local — usual precedence), key `goalFlow`:

```json
{
  "goalFlow": {
    "models": {
      "clarify": "", "decide_goals": "", "implement_goal": "",
      "verify_goal": "", "summarize": ""
    },
    "maxTurns": {
      "clarify": 10, "decide_goals": 6, "implement_goal": 25,
      "verify_goal": 12, "summarize": 4
    },
    "maxPhaseAttempts": 5,
    "skipClarify": false,
    "limits": {
      "maxGoals": 1000, "maxGoalTextChars": 4096,
      "maxReasonChars": 2048, "maxReceipts": 128
    },
    "budget": { "maxTokens": 0, "maxCostUSD": 0, "maxDuration": "" }
  }
}
```

* Empty model = the session's model. A per-phase model is checked against
  `availableModels` like `/model`.
* Invalid values fall back to the default and are reported by `onlybash
  config check` / `/doctor`; values above the ceilings (020 §6, attempts 20)
  are clamped and reported. Never a start-up crash (agenthicc's
  `_positive_int` rule).
* Env vars, registered in `internal/envvar` and documented in the generated
  `docs/env-vars.md`: `ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS`,
  `ONLYBASH_GOAL_FLOW_MAX_GOALS`, and `ONLYBASH_DISABLE_GOAL_FLOW`, which
  removes `/goal-flow`, the flags and the start route (existing runs stay
  readable). In waves 1–2 goal-flow is available only with
  `ONLYBASH_EXPERIMENTAL_GOAL_FLOW=1`; wave 3 removes that gate.
* `/config` and `docs/configuration.md` show the effective `goalFlow`.

### 4. Background lifecycle

The daemon drives the run (018); the CLI process may exit. `--bg` sessions
with a run appear in the hub; attach shows it (025 §6). A run's give-up
question in a background session waits in the hub's question queue for the
normal question timeout, then stops the run (023 §4).

## Public surface

Flags, subcommands, settings and env vars above; `docs/reference.md`,
`docs/configuration.md`, `docs/config-guide.md`, `docs/env-vars.md`,
`docs/guides/goal-flow.md`.

## Tests

* CLI parsing table: flag combinations, usage errors, `--help` text.
* Print mode against the scripted provider: exit codes, JSON result shape,
  stream-json event lines.
* Settings: defaults, clamping, invalid values reported, per-phase model
  validation, env var precedence, `ONLYBASH_DISABLE_GOAL_FLOW`.
* `goal-flow list/show/skip` against an in-process daemon.

## Implementation notes (P157)

- Flags `--goal-max`/`--goal-flow` (the user-facing name is goal-max since
  PRD-024's rename; both spellings work everywhere), `--goal-max-goals FILE`,
  `--skip-clarify` (`cmd/onlybash/cli_goalflow.go`). TUI: `Options.GoalFlow`
  starts the run at launch. `-p`: `runGoalFlowPrint` follows the run's
  event long-poll, answers give-up questions "Stop", and marks the run
  `goal_flow_headless` so phases get no `ask_user_question` and approvals
  refuse rather than park. `--bg`: `StartWorkflow` on the background session.
- `onlybash goal-max list|show|goals|pause|resume|cancel|add|skip|postpone|delete|first|logs`;
  goals are numbered as `goals` shows them. A new `GET /v1/workflow-runs`
  lists every session's runs (the PRD's `list` needed it); `agents --json`
  gains `goal_max`.
- Settings `goalFlow` (`internal/config/goalflow.go`): `models`,
  `maxPhaseAttempts`, `skipClarify`, `limits`; env
  `ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS`, `ONLYBASH_GOAL_FLOW_MAX_GOALS`,
  `ONLYBASH_DISABLE_GOAL_FLOW` (403 `goal_flow_disabled` on start; the TUI
  refuses `/goal-max <intent>`). A per-phase model reaches the task through
  `workflow_phase_model`; `PhaseSpec.Model` had been ignored by the server.
- Tests: `TestResolveGoalFlow`, `TestGoalFlowAndAutoUpgradeMerge`,
  `TestStartOptionsFromSettings`, `TestGoalFlowSettingsApplied`,
  `TestGoalFlowDisabled` (S15), `TestListAllWorkflowRuns`,
  `TestGoalFlowPrintJSONAndSubcommands` (S12), `TestGoalFlowPrintGiveUpExitsOne`,
  `TestGoalFlowFlagValidation`, `TestFlowLaunchAndDisabled`, `TestAgentsJSON`.
- Inventory goldens: the CLI gains `goal-flow`, `goal-max` and the
  `goalFlow.*` settings keys; routes gain `GET /v1/workflow-runs`.
- Differences: settings `maxTurns` and `budget` are not added. Per-phase
  `maxTurns` is superseded by `maxPhaseAttempts` (this PRD says so), and a
  run-wide token/cost/duration budget is left for a later PRD: the
  per-task `--max-budget-usd` still applies to print mode. The guide lives
  in `docs/reference.md` ("Goal-max without the TUI") and `docs/tui.md`
  rather than a separate `docs/guides/goal-flow.md`.

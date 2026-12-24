# PRD-078: What was spent per day and per project

Status: implemented · Wave: — · Depends on: 056 (what a run costs)

Research: [054](054-other-harnesses-study.md), number 6 of the shortlist; Claude Code's
[costs](https://code.claude.com/docs/en/costs.md) and
[application data](https://code.claude.com/docs/en/claude-directory.md), read on 2026-12-23
([notes](../../research/claude-code-agent-ux/usage-and-costs.md)).

## Problem

`/usage` shows this conversation only. Each finished run has its `cost_usd` in an event, and nothing adds
them up. Runs that failed or were cancelled have no total at all, and a deleted conversation takes its
costs with it.

## What Claude Code does

- `/usage` has a Session block: estimated cost, durations, and per model the input, output, cache read and
  cache write tokens with their cost. On a subscription it adds plan limits and a breakdown by skill,
  subagent, plugin and MCP server; `d` and `w` switch between the last 24 hours and 7 days. It has no
  spending per project.
- Historical totals are kept in `~/.claude/stats-cache.json`, apart from the conversations. Its
  documentation lists that file under "kept until you delete them", the 30-day cleanup of transcripts leaves
  it alone, and `claude purge` does not name it among what it deletes. So **a deleted conversation still
  counts**. This is read from the documentation, not tried.
- Its documentation does not say whether `--no-session-persistence` runs are in the totals. It says that
  their transcript is not written, and its changelog that `/stats` "reads large session transcripts". So
  they are most likely left out.

## Goal

`onlybash usage [--days N] [--json]` and `/usage` show tokens and cost per day, project and model for all
conversations, subagents included and counted once.

## Non-goals

- Limits and warnings (added by card #358, see below) and plan usage. Attribution to skills or MCP servers.
- The provider's bill: these are estimates, as in Claude Code.

## Design

**Deleted conversations count**, as in Claude Code: the money is spent. So the sums cannot be read from the
tasks, and the store keeps them apart: one row per day, project and model with the token counts, the cost
and `unpriced`, the tokens whose model had no known price. A row names no conversation and holds no text.

**What is recorded.** Every model reply that is paid for, when it arrives, at the price in effect when it
was sent: turns, compactions and `web_fetch` answers of a run (`charge`), and `/compact` and goal checks
between runs (`pricedCall`). A subagent is a run of its own and is recorded there only. Failed and
cancelled runs count, and a crash loses nothing that was recorded.

**`--no-session-persistence` runs are not counted**: such a run leaves nothing behind, and a project's path
with a day is something. The client marks the run with the task metadata `no_spending`; subagents and the
phases of a goal-max run get the mark too, and `/compact` and goal checks look at the session's newest task.
A mark of its own, because with `--input-format stream-json` the client leaves out `no_session_persistence`
and deletes the session itself, and because `/btw` uses that key for its copy of a conversation that is kept:
what `/btw` costs counts.

**Project** is the folder of the run. A git worktree, and a subagent's own worktree, count as the main
checkout. **Day** is the calendar day where the server runs.

**Unknown prices.** A cost without a price is shown as `unknown`, a mixed sum as `$1.50 + unknown`; in JSON
`cost_usd` is `null` and `unpriced_tokens` says how much it leaves out. A price of 0 is a price. Setting
`modelPricing` later does not change what was recorded.

**Stores.** File store: `spending.jsonl` beside `state.json`, one line per reply, summed in memory and
rewritten to one line per row at start when it has grown. PostgreSQL: table `spending`, one upsert per
reply. The rewritten file is on disk before it takes its name, so a power cut leaves no empty one. A report
reads rows, so its time depends on days × projects × models and not on the number of tasks.

**Before the upgrade.** When the sums do not exist yet, they start from the finished runs that are still
stored. These say less: the model is the one the conversation uses now, cached tokens are not known, a cost
of 0 is taken as unknown, and failed, cancelled and deleted runs are missing. Runs stored with
`no_session_persistence`, and their subagents, are left out; that includes earlier `/btw` questions.

**HTTP.** `GET /v1/spending?days=7`. **Screen.** `/usage` shows it below the session's figures: `d` today,
`w` 7 days (the default), `m` 30 days, `r` reload, with a line for loading, for nothing spent, and for an
error. `onlybash usage` prints the same. The command and the route are the two new lines in the CLI and
route inventories (PRD-036).

## Budget, warning and all days (card #358, issue #49)

- `defaultSessionBudgetUsd` limits a conversation that has no other budget. The order and
  the rules are in [configuration.md](../configuration.md#budgets). What a turn cost is saved
  with the task (`spent`), in the write that ends it, so both stores have it without a new
  table. Only when the setting is in force are a conversation's earlier turns read.
- Claude Code has `--max-budget-usd` for print mode and documents no default budget and no
  warning, so nothing here differs from it unless you set one.
- Replies are gathered for 250 ms and written as sums. Before, each reply was a write of its
  own, and in PostgreSQL all runs of a project and model wait for the same row. The price: a
  crash can lose the last moment, where a reply was safe before.
- `/usage`: `a` for all days, by month, and bars.

## Privacy

The sums keep a project's path after its conversations are deleted, but nothing of
`--no-session-persistence` runs. To start again, stop the daemon and delete `spending.jsonl`; it then
starts from the conversations that are still stored.

## Known limits

- Sessions on another host are counted by that host's server.
- On a shared server the report covers everybody who uses it.
- A worktree made by hand counts as its main checkout only for replies recorded since the upgrade.

## Tests

`internal/store/spending_test.go` (both stores, 10,000 earlier runs), `internal/api/spending_test.go`,
`internal/server/spending_test.go` (counted once; unsaved runs not at all, in both stores),
`internal/tui/spending_test.go` (states), `cmd/onlybash/cli_usage_test.go`.

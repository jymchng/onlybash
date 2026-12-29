# AGENTS.md

Instructions for any autonomous agent (Claude Code, Codex, OnlyBash itself, or a
human in a hurry) working in this repository.

## What this project is

OnlyBash is an Agent API + model-first runtime + distributed session fabric, written in
Go. It is a working system, not a demo: handlers are strict, state transitions
are validated, resources are bounded, and tests cover the failure modes.

Before changing anything, read:

1. `docs/ARCHITECTURE.md` — the layer model and invariants.
2. `docs/protocol.md` — the AMP envelope and delivery semantics.
3. `docs/api.md` — the HTTP surface.
4. `docs/tui.md` — the visual language of the terminal client.

## Ground rules

* **Never prescribe workflow in the runtime.** The minimal-harness philosophy is the
  product. If a change encodes "always do X then Y" in a system prompt or the
  loop, it is probably wrong. Constraints belong in budgets, sandboxes and
  approvals.
* **Keep working memory separate from operational state.** `transcript.json` is
  model-editable. Task state, checkpoints, budgets and artifacts live in the
  store. Never rebuild task state from a transcript.
* **At-least-once, idempotent handlers.** Any handler that mutates state must
  claim an idempotency key first or use compare-and-swap.
* **Validate transitions in `core`.** `TaskState.TransitionTo` is the single
  source of truth. Do not hand-roll transitions elsewhere.
* **No hidden global state.** Dependencies (store, fabric, provider, executor)
  are injected through constructors. Tests must be able to run two independent
  servers in one process.
* **Keep `REQUIREMENTS.md` and `PROGRESS.md` current.** Log every
  instruction the project owner gives in `REQUIREMENTS.md`, with its status
  (✅ / 🚧 / ⏳), as soon as it is given. Record what was done, its evidence
  and what is still open in `PROGRESS.md` whenever a piece of work is
  finished or its state changes. Both are internal and never committed: see
  [Internal files](#internal-files-keep-them-never-commit-them).
* **Record every question and answer in `ANSWERS.md`.** When the project
  owner asks a question, append it with the date, the question as asked and
  the answer given (with the files or evidence it rests on), as soon as it is
  answered. It is internal too: never commit it.
* **Note every answer down in a guide as well.** Each answer that tells a
  user how to do something, or how OnlyBash behaves, also goes into a
  user-facing guide: [`docs/guides/questions-answered.md`](docs/guides/questions-answered.md)
  (one section per question, written as instructions for the current
  version), or the topic guide it belongs to (`docs/config-guide.md`,
  `docs/tui.md`, …). `ANSWERS.md` is the dated record; the guide is what
  users read, so keep it up to date: when a fix changes an answer, update
  the guide too.
* **Bypass mode asks in one case, and only in that one.** Before `rm` or `rmdir`
  on the home folder, the disk or the working folder a person is asked, in every
  mode that can ask; with nobody there it is refused, and no rule or hook approves
  it (PRD-075, the owner's decision of 2026-12-23 to follow Claude Code). The check
  reads the command's text and can miss a command. Do not present it as a boundary,
  and never test it by running such a command.
* **Respect budgets.** Every model call and tool call must update the resource
  meter and honour cancellation, deadline, token and cost limits.
* **Record findings and discoveries about Claude Code.** Whenever you study
  Claude Code — its TUI, CLI, behaviour, files, screenshots, error messages —
  write down what you found (what it does, the exact text/behaviour, the
  capture or reference) in the repository as soon as you learn it: in
  `research/claude-code-agent-ux/` for TUI/agent behaviour, in
  `research/claude-code-cli/` for CLI/print mode, or the relevant
  `research/claude-code-settings/` for settings and env vars, and raw
  captures under `research/claude-code-agent-ux/screenshots/` when you take
  any. Findings are evidence
  for parity decisions (P36; see `docs/tui.md`), so do not leave them only in
  a conversation — write them down and commit them with the work. `ANSWERS.md`
  gets the questions/answers, `PROGRESS.md` the outcome (both untracked), and
  `research/` the observation itself (committed).

## Internal files: keep them, never commit them

Three files at the root of the main checkout are the project's internal
working record. They **ought to exist** and be kept current, but they **must
remain untracked**: they are listed in `.gitignore`, and no commit, branch or
pull request may contain them.

| File | Purpose |
| --- | --- |
| `REQUIREMENTS.md` | What was asked for: every instruction the project owner has given, numbered (`P…`, `T…`, `D…`), with its status (✅ done / 🚧 in progress / ⏳ queued) and where it was delivered. Read it to learn what is wanted and what is still owed. |
| `PROGRESS.md` | What was done: one dated entry per piece of work, newest first, with the outcome, its evidence (tests, captures, PRs, releases) and what is still open. Read it to pick up where the last agent stopped. |
| `ANSWERS.md` | What was asked and answered: every question the owner asked, with the date, the question as asked, the answer given and the files or evidence it rests on, newest last. Read it before answering again. |

* **If one is missing** (a fresh clone has none of them), create it with a
  title and the purpose above, and start recording. Do not take its absence
  as a sign that the record is no longer kept.
* **Never `git add -f` them**, and do not remove them from `.gitignore`.
  `git ls-files PROGRESS.md REQUIREMENTS.md ANSWERS.md` must print nothing.
* **In a worktree they do not exist**, because git only checks out tracked
  files. Do not create copies there: an agent in a worktree reports its
  outcome, and the orchestrator records it in the main checkout.
* **Checking out a commit from before they were untracked overwrites them**
  without a warning, because they are ignored, and switching back deletes
  them. Look at old commits in a separate worktree, or back the files up
  first.
* **Nothing committed may depend on them.** Do not link to them from tracked
  files. Whatever a user or contributor needs goes into the guides, the PRDs,
  `CHANGELOG.md` or `evidence/`.

## Conventions

* Go 1.26, standard project layout, `internal/` for everything not public.
* Errors: wrap with `%w`, sentinel errors live beside the interface they belong
  to (`store.ErrNotFound`, `fabric.ErrNoRoute`, …).
* Contexts: accept `context.Context` first; never store it in a struct.
* JSON field names: `snake_case`; IDs are prefixed (`agt_`, `ses_`, `tsk_`,
  `ckpt_`, `msg_`, `art_`, `apr_`).
* Tests: table-driven where natural, `t.Parallel()` where safe, fake provider
  and in-memory store for runtime tests. No test may require network access.
* Timestamps: RFC 3339 UTC. Never store local time.
* One public package per concern; avoid `util`/`common` grab-bags.

## Commands

```sh
make build      # ./bin/onlybash
make test       # go test ./... (with race)
make lint       # go vet + gofmt + go build checks
make e2e        # end-to-end scenario suite
make run        # server on :8080 with in-memory backends
make tidy       # go mod tidy
```

## Definition of done

A change is done when:

1. `go build ./...` and `go vet ./...` are clean.
2. `go test -race ./...` passes, and new behaviour has tests.
3. Public HTTP changes are reflected in `docs/api.md`.
4. Wire-format changes are reflected in `docs/protocol.md`.
5. No new dependency without a strong reason; prefer the standard library.
6. `CHANGELOG.md` has an entry under *Unreleased*. Before `dev` is merged
   into `main`, run `scripts/changelog-cut.sh` on `dev` and commit it, so the
   entries become the section of the version CI tags next (one section per
   release; CI publishes it as the release notes).

## Where things live

| Concern | File(s) |
| --- | --- |
| Agent/task/session model | `internal/core/types.go` |
| AMP envelope | `internal/core/message.go` |
| State machine | `internal/core/types.go` (`TaskState`) |
| Model loop | `internal/runtime/loop.go` |
| System prompt | `internal/runtime/prompt.go` |
| Tools | `internal/runtime/tools*.go` |
| Skills (SKILL.md discovery) | `internal/skills/` |
| Plugins (format, fetching, approvals; settings) | `internal/plugins/`, `internal/config/plugins.go` |
| MCP client, config, connections | `internal/mcp/`, `internal/config/mcp.go`, `internal/server/extensions.go` |
| Workspace + transcript | `internal/runtime/workspace.go` |
| Resource meter | `internal/runtime/meter.go` |
| File snapshots, `/rewind` | `internal/snapshot/`, `internal/server/snapshots.go`, `internal/tui/rewind_*.go` |
| Registry/routing | `internal/fabric/registry.go`, `internal/fabric/fabric.go` |
| Transports | `internal/fabric/transport_*.go` |
| Persistence | `internal/store/` |
| HTTP API | `internal/api/` |
| CLI/TUI | `cmd/onlybash/`, `internal/tui/` |
| Page of the browser UI | `internal/webui/` (contract: `docs/web.md`) |
| Website (onlybash.uvwx.ai) | Not here: its own repository, `onlybash-website` (split out with its history). It reads `internal/config/defaults/providers.json` from this repo's main branch, so a provider change here reaches the site on its next build. |

## Anti-patterns seen in this space

* Turning every capability into a bespoke tool. Prefer one general Bash tool and
  let the model compose.
* Auto-summarising the transcript on a fixed schedule. Offer memory tools; do
  not force compaction.
* Treating NATS subjects as authorisation. Authenticate and authorise every
  message.
* Delegating work while passing the parent's credentials. Children get their own
  scoped configuration.

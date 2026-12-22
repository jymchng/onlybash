# CLAUDE.md

See [AGENTS.md](AGENTS.md) — it is the canonical instruction file for this
repository and applies to Claude Code, Codex and any other agent.

Quick reminders:

* Read `docs/ARCHITECTURE.md`, `docs/protocol.md`, `docs/api.md` and
  `docs/tui.md` before non-trivial changes.
* The minimal-harness philosophy is the product: do not prescribe workflow in the
  runtime; enforce limits in budgets, sandboxes and approvals.
* `internal/core` owns the task state machine; validate through
  `TaskState.TransitionTo`.
* `go build ./... && go vet ./... && go test -race ./...` must be clean.
* Update `docs/api.md`, `docs/protocol.md` and `CHANGELOG.md` with your change.
* Always log the owner's instructions in `REQUIREMENTS.md` (with status) and
  save progress (what was done, evidence, what is open) in `PROGRESS.md`.
* Record every question the owner asks, and the answer given, in
  `ANSWERS.md`, and note the answer down in a guide too
  (`docs/guides/questions-answered.md` or the topic's guide), updating it when
  a fix changes the answer.
* `REQUIREMENTS.md`, `PROGRESS.md` and `ANSWERS.md` are internal: they ought
  to exist but must remain untracked. Never commit them (see "Internal files"
  in `AGENTS.md`).

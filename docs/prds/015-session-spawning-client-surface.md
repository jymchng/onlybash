# PRD-015: Client surface for spawned sessions — TUI, agents hub, CLI

Status: implemented (local part v0.8.115, remote part v0.8.116) · Wave 1 (local part: needs 009, 010), Wave 2 (remote part: needs 012) · Depends on: 009, 010, 012 · Enables: 016's live run

## Problem

The TUI renders known tools by display name (`internal/tui/render.go`:
`task` → `Agent`, `send_message` → `SendMessage`) and draws agent rows from
`subagent.*` events (`tui/tool_rows.go`, `tui/agents_state.go`). A
`spawn_session` call would show as a generic `Spawn_session` row with raw
JSON; the hub would list the session but not who spawned it or where it
runs; `onlybash attach`, `logs`, `stop` and `rm`
(`cmd/onlybash/cli.go:98`) only know local session ids; and a remote
session's approval prompt has nowhere to appear locally.

## Goal

Spawned sessions look and behave like Claude Code's background sessions:
the call renders as one readable row with its result; the hub groups and
labels them (spawner, host, state); every session command takes
`<host>:<name|id>`; remote prompts can be answered locally when forwarding
is on.

## Design

1. **Tool rows** (`render.go`):
   * `spawn_session` → display name `Session`; preview
     `name · project_dir` and, for remote, `@host`. Result line:
     `⎿ Started "<name>" (<id>) · onlybash attach <name>` or the error.
   * `session_status` → `SessionStatus`; preview `action <name>`; result:
     one line of status (`running · 3 turns · $0.12`) or, for `output`,
     the entries folded under ctrl+o like other long outputs.
   * Notices from 010 render as a system row in the transcript:
     `● Session "<name>" finished: completed · $0.31` with the answer folded.
   * No indentation for the call rows (P73's rule: indentation is for
     output under a call).
2. **Agents hub** (`tui/agents_hub.go`):
   * spawned sessions are grouped under their spawner (tree like subagent
     rows, `maxTreeDepth`), with a `spawned` marker;
   * a host column/badge (`local` hidden, `build-box` shown), and state
     `unreachable` for a lost host (012);
   * actions on a remote row: enter = attach (through the local daemon's
     proxy), ctrl+x = stop (asks), and delete removes the mirror only
     ("the remote session keeps running on build-box"), with a second
     confirmation offering to delete it on the host as well.
3. **Attach to a remote session.** The local daemon proxies the remote
   session's API under `/v1/remote/hosts/{host}/…` (sessions, tasks,
   events stream, messages, approvals), so the TUI's attach code path works
   unchanged against a `client.Client` rooted at that prefix. Typing in an
   attached remote session sends to the remote session (012's forwarding);
   Esc cancels its turn on the host.
4. **CLI.** `onlybash agents` lists spawned and remote sessions with
   `HOST` and `SPAWNED BY` columns (`--host <name>` filters);
   `attach`, `logs`, `stop`, `rm` accept `<host>:<name|id>`;
   `onlybash remote …` from 011.
5. **Forwarded approvals.** When a remote host has `forwardApprovals: true`
   (012 §6), the follower mirrors that session's pending approvals and
   questions; the TUI shows them like a background session's prompt, naming
   the host; the answer goes back through
   `POST /v1/approvals/{id}/decision` on the host.
6. **Footer.** The agent counter includes spawned sessions that are running
   (`n agents`), with remote ones counted separately (`2 agents · 1 on
   build-box`).

## Public surface

* Local proxy routes `/v1/remote/hosts/{host}/…` (`docs/api.md`).
* CLI argument form `<host>:<name|id>`; `agents --host`.
* `docs/tui.md` (rows, hub, footer), `docs/guides/` (a "Sessions on other
  machines" guide).

## Compatibility and parity

Claude Code: `claude agents` lists background sessions; `attach`, `logs`,
`stop`, `rm` take an id or part of the name; background-agent completion
shows a notice in the parent; cloud sessions open with `--cloud <id>` or
`--teleport`. This PRD maps those onto OnlyBash's hub and CLI. Rendering
follows `docs/tui.md` and P36's parity rule; captures go to
`research/claude-code-agent-ux/screenshots/` when Claude Code is compared.

## Risks

* **Proxy as an attack surface:** the proxy routes require the local
  control key and use the host's token (011); they never expose the
  token to the client.
* **Hub clutter:** spawned sessions collapse under their spawner by default.

## Tests

* Golden renders: `TestRenderSpawnSessionRow`,
  `TestRenderSessionStatusRow`, `TestRenderSpawnNotice`.
* `TestHubGroupsSpawnedUnderSpawner`, `TestHubShowsHostAndUnreachable`,
  `TestHubDeleteRemoteMirrorOnly`.
* `TestAttachRemoteThroughProxy` (two servers), `TestForwardedApproval`.
* CLI: `TestAgentsListShowsHostAndSpawnedBy`, `TestStopAcceptsHostPrefix`.

## Acceptance

tmux capture: a turn spawns one local and one remote session; both rows
render as specified; the hub shows them under the main session with host
badges; `onlybash attach box:<name>` opens the remote transcript; a forwarded
permission prompt from the remote session is answered locally and the
remote turn continues.

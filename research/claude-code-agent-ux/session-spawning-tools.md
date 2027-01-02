# Claude Code 2.1.353: spawning and reaching sessions

Observed 2026-12-19 from a live Claude Code 2.1.353 session (the tools it
offered the model, cross-session messages it delivered) and from
`claude --help` (raw capture: `research/claude-code-cli/2.1.353-help.txt`).
Evidence for PRD-008…016 (`docs/prds/`).

## CLI: where sessions run

| Flag / command | What it does (help text, summarised) |
| --- | --- |
| `--bg`, `--background` | Start the session in the background and return at once; prints the id that `attach`, `logs`, `stop` and `rm` take; `claude agents` lists them. With `--resume <id>` it continues that session in the background, or starts a copy when it is already running. |
| `attach <id\|name>` | Open a background session in this terminal (part of the name works). |
| `logs <id\|name>` | Print a background session's recent terminal output. |
| `stop\|kill <id>` | Stop a background session; the conversation is kept. |
| `rm <id>` | Remove a background session from the list and delete its worktree when safe; the conversation is kept. |
| `respawn [id] [--all]` | Restart background sessions so they run the current version. |
| `--cloud [description\|session_id\|url]` | Create a cloud session with the description, or attach to an existing one. |
| `--environment <id>` | Create a cloud session on a self-hosted environment (`ccpool_…`). |
| `--remote-control [name]` | Start an interactive session that can be driven remotely. |
| `--teleport [session]` | Resume a teleport (cloud) session locally. |
| `-w, --worktree [name]` / `--tmux` | Run the session in its own git worktree, optionally in a tmux session. |
| `--session-id <uuid>`, `--fork-session`, `-n/--name` | Pick the id, fork on resume, name the session (also names a cloud session). |

## Tools the model gets

* **Agent** (subagents). Fields seen: `description`, `prompt`,
  `subagent_type` (named agent types, or `fork` to inherit the whole
  conversation), `model`, `effort`, `run_in_background`, and
  `isolation`: `worktree` (own git worktree) or **`remote`** ("launches the
  agent in a remote cloud environment; always runs in background; availability
  is gated"). Subagents run in the background; the parent is notified when one
  completes and must not predict or fabricate a pending agent's result.
* **ListAgents**: lists everything `SendMessage` can reach: in-process
  subagents, teammates, **other local Claude sessions on this machine**, the
  user's **cloud sessions**, and (with Remote Control) sessions on other
  machines. Each row is `name [ref]`; the name is the address. Long listings
  page with a cursor.
* **SendMessage**: `to` (a name from ListAgents, `name [ref]` only to
  disambiguate), `message`, optional `notify_when_idle` (a one-shot notice
  when a session on this machine next goes idle or exits; a pure
  subscription when sent without a message). Rules stated to the model:
  a successful send means delivered, not read; a session in a different
  permission mode may hold the message for its user's approval; a peer
  cannot grant permissions; never ask a peer to do what this session was
  denied ("permission laundering").
* **RemoteTrigger**, **schedule** (cloud tasks on a cron or once), and
  `SendToProject` exist as further ways to start work elsewhere.

## Cross-session delivery as received

A message from another local session arrived in the conversation as:

```
<cross-session-message from="uds:/tmp/cc-socks-1002/1269902.sock"
  from-name="SXH session ID" from-mode="prompting"> … </cross-session-message>
```

* Local sessions are addressed through per-process Unix domain sockets under
  `/tmp/cc-socks-<uid>/<pid>.sock`.
* `from-name` is the sender's session name, `from-mode` its permission mode.
* The receiving harness tells the model the text came from another session,
  that it is a teammate's request (not the user's), and that it cannot grant
  escalation; the reply goes to the `from` address.
* An action requested by a peer was independently checked against the
  receiving session's own permission policy (an auto-mode classifier
  refused a release a peer relayed until the user approved it in that
  session).

## What OnlyBash has at v0.8.111

* `task` tool → in-process subagent (own agent, task, session, worktree),
  always background, answer delivered as a notice (`internal/runtime/tools_task.go`,
  `internal/server/delegator.go`).
* `send_message` → subagents, the parent, other sessions **of the same
  daemon** (`internal/runtime/tools_message.go`, `internal/server/messenger.go`).
* `onlybash --bg`, `agents`, `attach` (CLI) — not reachable from a tool.
* The fabric (`internal/fabric`) routes AMP envelopes between machines over
  NATS, but nothing consumes a session inbox to start work, and no tool or
  settings name a remote server.

## A goal without a terminal (card #544)

In Claude Code a session of the background is a process of its own, so a `/goal`
set in it goes on when no terminal shows it. OnlyBash's daemon does the same since
card #544: a terminal hands the goal over (`hand_over`, `docs/api.md`) when it leaves
a session of the background. Inferred from how its sessions run, not watched with a
goal in Claude Code 2.1.355.

# PRD-015: Safety envelope for spawned sessions — permissions, budgets, limits, scopes, audit

Status: proposed · Depends on: 009 · Lands with: 009 (local rules), 012/014 (remote rules)

## Problem

A spawned session is a **top-level** conversation: unlike a subagent it is
not torn down with its parent and it can be attached to and continued. That
makes it a way around every limit unless the infrastructure says otherwise:
a run in `plan` or `manual` mode could spawn a `bypassPermissions` session;
a run could spawn sessions without bound; a session could spawn sessions
that spawn sessions; a remote spawn sends a prompt (and maybe a git bundle)
off the machine; and the server's single bearer token
(`internal/api/routes.go:94`, compared with `!=`, not in constant time)
lets any holder do everything. The rule "delegation only narrows"
(`docs/ARCHITECTURE.md`) must hold for sessions too, enforced in code, not
in prompts.

## Goal

Spawning is a permission-gated action whose result can never be more
capable than its spawner; spawn counts and depth are bounded; remote
spawning needs explicit consent and a scoped credential; every spawn is
audited.

## Design

1. **A new permission class** `permSpawn` in `runtime/permissions.go` for
   `spawn_session`, and `session_status action=stop` on a session the
   conversation did not spawn:

   | Spawner's mode | Local spawn | Remote spawn |
   | --- | --- | --- |
   | `plan` | refused (read-only) | refused |
   | `manual`, `dontAsk` | ask / refused unless an allow rule | ask / refused unless an allow rule |
   | `acceptEdits` | ask | ask |
   | `auto` | allowed unless the classifier judges it risky | ask |
   | `bypassPermissions` | allowed | allowed only with `remoteHosts.<h>.allowSpawn` |

   Allow rules use the existing syntax: `spawn_session(local)`,
   `spawn_session(host:build-box)`.
2. **Mode narrowing.** The spawned session's permission mode is the
   requested mode if it is at most as permissive as the spawner's current
   mode, else the call fails with the reason. Order (least → most):
   `plan` < `dontAsk` < `manual` < `acceptEdits` < `auto` <
   `bypassPermissions`. `bypassPermissions` additionally requires that
   bypass was enabled at launch for the daemon (existing rule) and the
   setting `spawnSessions.allowBypass: true`. Allow rules and
   `--add-dir` grants are **not** copied; the spawned session starts with
   the settings of its project folder, like any new session.
3. **Sandbox root.** The spawned session's root is its `project_dir`. A
   `project_dir` outside the spawner's root (and its `--add-dir`s) is an
   `ask` in every mode below `bypassPermissions`.
4. **Limits** (settings `spawnSessions.*`, env overrides):
   * `maxPerConversation` (default 8): live sessions spawned by one
     conversation (P105's `conversationID`);
   * `maxLive` (default 16): live spawned sessions on the daemon;
   * `maxDepth` (default 2): a session spawned by a spawned session counts
     one deeper (`spawned_by` chain); beyond it the tool is not offered;
   * per host `remoteHosts.<h>.maxSessions` (011).
   Limits are checked under a store lock at spawn time (CAS on a counter
   record), so parallel tool calls cannot overshoot.
5. **Budgets.** Each spawned session gets its own budget from the agent's
   execution config, as any new session. Spawning does not draw down the
   spawner's budget, but the spawner's cost line lists spawned sessions'
   costs (010's notice carries `cost_usd`).
6. **No inherited credentials.** Local: the session runs under the same
   daemon and provider configuration (nothing new is granted). Remote:
   nothing from the local daemon (provider keys, settings, env, tokens)
   is sent; the remote server uses its own (012 test
   `TestRemoteSpawnSendsNoLocalSecrets`).
7. **Scoped API tokens** for remote servers. `ONLYBASH_API_TOKEN` keeps full
   access. New `ONLYBASH_API_TOKENS` (or `apiTokens` in server settings):
   `[{ "id": "laptop", "hash": "sha256:…", "scopes": ["read","sessions","spawn"] }]`.
   Scopes: `read` (GET routes), `sessions` (tasks, messages, cancel),
   `spawn` (`/v1/remote/spawn`, `/v1/remote/bundles`), `fabric`
   (`/v1/fabric/messages`), `admin` (everything else). Comparison is
   constant-time (`crypto/subtle`); the request's token id is recorded in
   events (`principal`).
8. **Messages from other sessions are not the person.** A `send_message`
   or forwarded remote message is delivered framed as coming from another
   agent (sender name, host, session id, its permission mode), never as a
   user turn; it cannot answer a pending approval or question, change the
   permission mode or trigger `bypass`. The runtime enforces this by the
   message's origin field, not by prompt wording. (Claude Code tells its
   model the same about cross-session messages: a peer cannot grant
   escalation; see `research/claude-code-agent-ux/session-spawning-tools.md`.)
9. **Approvals in spawned sessions.** A spawned session's prompts go to the
   person who can answer them: locally the TUI shows them like a background
   session's (existing `prompt_user`); remotely, the remote server's
   person, or, with `forwardApprovals`, the spawner's person (016). An
   unanswered prompt never defaults to allow.
10. **Audit.** Events `session.spawned` (spawner task), `session.spawn_denied`
    (with the rule that denied it), `session.stopped_by` (who stopped it),
    and on remote servers `remote.spawn` with the token id.

## Public surface

* Permission class and allow-rule syntax (`docs/configuration.md`,
  "Permissions").
* Settings `spawnSessions.{enabled, allowBypass, maxPerConversation,
  maxLive, maxDepth}`; env `ONLYBASH_MAX_SPAWNED_SESSIONS`,
  `ONLYBASH_MAX_SPAWN_DEPTH`.
* Server `ONLYBASH_API_TOKENS` / `apiTokens`; scope errors are `403
  forbidden` with the missing scope (`docs/api.md`, error model).
* Events above (`docs/api.md`).

## Compatibility and parity

Claude Code's subagents run under the parent's permission mode and its
cross-session messages carry the sender's mode and cannot grant escalation;
OnlyBash already gives subagents the parent's mode (`delegator.go`). This
PRD extends the same narrowing to sessions. Existing single-token servers
keep working; `ONLYBASH_API_TOKEN` stays full-access.

## Risks

* **Too strict for automation:** allow rules and `auto` mode cover
  unattended use; limits are settings.
* **Counter drift** if a daemon dies mid-spawn: counters are recomputed from
  the store (`spawned_by` and status) at daemon start.

## Tests

* `TestSpawnModeNarrowing` (table over spawner × requested modes),
  `TestSpawnRefusedInPlanMode`, `TestSpawnAskInManual`,
  `TestSpawnBypassNeedsSetting`.
* `TestSpawnLimitsUnderConcurrency` (20 parallel spawns, cap 8 → 8).
* `TestSpawnDepthLimitHidesTool`.
* `TestPeerMessageCannotAnswerApproval`, `TestPeerMessageCannotChangeMode`.
* `TestScopedTokens` (each scope × route class; tokens compared with
  `subtle.ConstantTimeCompare` against stored hashes).
* `TestSpawnAuditEvents`.

## Acceptance

In `manual` mode a spawn asks and a denial is recorded; in `plan` mode it is
refused; requesting `bypassPermissions` from `acceptEdits` fails with the
narrowing reason; the ninth spawn in one conversation fails with the limit;
a remote server with a `read`-only token refuses `/v1/remote/spawn` with
`403` naming `spawn`.

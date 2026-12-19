# Claude Code session id header (2.1.353)

Live capture relayed by the sxh session on 2026-12-19 (sxh v0.1.107 work):

- Claude Code 2.1.353 sends `X-Claude-Code-Session-Id: <session UUID>` (the
  `--session-id` value when given) on every model request, helper calls
  included; also `x-app: cli`.
- It does not expand `${VAR}` or `$VAR` in `ANTHROPIC_CUSTOM_HEADERS` (from
  the process env or `settings.json` `env`), and `customHeadersHelper` gets no
  `CLAUDE_CODE_SESSION_ID`, so configuration alone cannot produce a
  per-conversation header.
- Command Code's Provider API refuses requests without a session id
  (`session_id_required`, HTTP 400) from 2026-12-23 00:00 UTC. It reads
  `CommandCode-Session-Id` and falls back to `X-Claude-Code-Session-Id`,
  `X-Session-Id` and others:
  https://commandcode.ai/docs/troubleshooting/errors/session_id_required

OnlyBash's parity: P103 (`internal/model/sessionid.go`, `docs/configuration.md`
"Session id headers").

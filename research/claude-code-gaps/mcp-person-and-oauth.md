# MCP: tools that want a person, and OAuth in the entry

Read on 2026-12-28 from the public page `mcp` (card #456).

- `_meta["anthropic/requiresUserInteraction"]: true` on a tool: every call is asked about, in every permission mode, without "don't ask
  again". Allow rules and an allow of a hook do not skip it. In `dontAsk` and with `-p` it is refused; an allow of
  `--permission-prompt-tool` becomes a refusal.
- `oauth.scopes` is one text with spaces between the scopes. Other fields: `clientId`, `callbackPort`, `authServerMetadataUrl` (https). A
  client's secret is never in the file: `MCP_CLIENT_SECRET`, or it is asked for.
- Servers on stdio get `CLAUDE_PROJECT_DIR`.

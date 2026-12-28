# Claude Code's OpenTelemetry export

Read 2026-12-28 from https://code.claude.com/docs/en/monitoring-usage,
/env-vars and /settings-reference. No product code was read. What OnlyBash
does is in [docs/monitoring.md](../../docs/monitoring.md).

| Claude Code documents | OnlyBash |
| --- | --- |
| needs `CLAUDE_CODE_ENABLE_TELEMETRY=1` and an exporter per signal | the same, as `ONLYBASH_ENABLE_TELEMETRY` |
| exporters `otlp`, `prometheus`, `console`, `none`; protocols `grpc`, `http/json`, `http/protobuf` | `otlp`, `none`; the two over HTTP. Others are named as a problem and nothing is sent |
| metrics every 60 s, delta unless the preference says cumulative | the same |
| a project's settings cannot turn it on or say where it goes; values that turn it off do count | a project can set none of the variables: the background service is shared by all projects |
| managed address, protocol and headers cannot be got round by a person's variable for one signal | the same. Managed headers without a managed address send nothing |
| subprocesses do not get `OTEL_*` | the same |
| names of a person's own agents read `custom` unless `OTEL_LOG_TOOL_DETAILS=1` | the same |
| events every 5 s; prompts, answers and tool details are `<REDACTED>` or left out unless `OTEL_LOG_USER_PROMPTS`, `OTEL_LOG_ASSISTANT_RESPONSES` or `OTEL_LOG_TOOL_DETAILS` ask | the same |
| `api_error` has the "Error message" | the kind of the error only: a provider's text can repeat the conversation or an address |
| `tool_decision` names tools of a person's MCP servers `mcp_tool` | the same, and in `tool_result` too |
| `DISABLE_TELEMETRY` is about Anthropic's own telemetry, not this export | the same |

## A library or by hand

Compared 2026-12-28, by the go.mod files on proxy.golang.org: the HTTP metrics
exporter `otlpmetrichttp` v1.48.0 brings about fifteen modules (the SDK, protobuf,
backoff, uuid…); the one for logs, `otlploghttp`, is at v0.24.0 and not declared
stable. OnlyBash writes the messages by hand (`internal/telemetry/otlp.go`,
about 150 lines), because

* it needs two messages, sums and log records, out of a large set;
* the rules on who may say where usage goes, and what an error may show, must
  hold for every variable, so one place has to read them all;
* a turn must not wait and a failed export must be merged into the next one,
  which would be code of its own around the library too.

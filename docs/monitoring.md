# Monitoring

OnlyBash can send usage metrics to an [OpenTelemetry](https://opentelemetry.io)
collector of your own: sessions, tokens, cost, changed lines, commits
and pull requests. The variables, metrics and attributes have the names in
[Claude Code's documentation](https://code.claude.com/docs/en/monitoring-usage),
so a dashboard made for Claude Code works.

**It is off until you turn it on.** OnlyBash's makers get nothing, with or
without it: everything goes to the address that you set, and to no other.

## Turn it on

In the shell that starts OnlyBash, or under `"env"` in `~/.onlybash/settings.json`:

```sh
export ONLYBASH_ENABLE_TELEMETRY=1
export OTEL_METRICS_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer KEY"   # if it needs one
onlybash restart
```

The first two are both needed. The background service sends the metrics, and it
reads the variables when it starts, so `onlybash restart` after a change.
`onlybash doctor` shows what is sent to which host, and says so when the running
service started with other variables than this terminal has.

| Variable | Meaning |
| --- | --- |
| `ONLYBASH_ENABLE_TELEMETRY` | `1` turns it on. `CLAUDE_CODE_ENABLE_TELEMETRY` is not read, so that a Claude Code around OnlyBash does not turn it on |
| `OTEL_METRICS_EXPORTER` | `otlp`; `none` sends nothing |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | the collector's address; `/v1/metrics` is added. Default `http://localhost:4318` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` (default) or `http/json` |
| `OTEL_EXPORTER_OTLP_HEADERS` | `name=value,name=value`; `%20` stands for a space |
| `OTEL_EXPORTER_OTLP_COMPRESSION`, `OTEL_EXPORTER_OTLP_TIMEOUT` | `gzip`; ms for one export (10000) |
| `OTEL_EXPORTER_OTLP_METRICS_…` | each of the last five for metrics only. `…_METRICS_ENDPOINT` is the whole address, nothing is added |
| `OTEL_METRIC_EXPORT_INTERVAL` | ms between two exports (60000) |
| `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE` | `delta` (default), or `cumulative`, which Prometheus wants |
| `ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS` | how long the end of the service waits for the last export (2000) |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | `service.name` (`onlybash`); attributes of your own, `team=core,cost_center=eng-1` |
| `OTEL_METRICS_INCLUDE_SESSION_ID`, `…_VERSION`, `…_ENTRYPOINT`, `…_RESOURCE_ATTRIBUTES` | which attributes each number has: yes, no, no and yes |
| `OTEL_LOG_TOOL_DETAILS` | `1` sends the names of your own subagents |

## What is sent

| Metric | Unit | Attributes |
| --- | --- | --- |
| `claude_code.session.count` | | `start_type`: `fresh` or `resume` |
| `claude_code.token.usage` | tokens | `type` (`input`, `output`, `cacheRead`, `cacheCreation`), `model`, `query_source` (`main`, `subagent`, `auxiliary`), `effort`, `agent.name` |
| `claude_code.cost.usage` | USD | the same without `type`; nothing for a model without a known [price](configuration.md#prices-and-costs) |
| `claude_code.lines_of_code.count` | | `type` (`added`, `removed`), `model`: what differs in the project's files after a turn, from its [snapshots](configuration.md#file-snapshots) |
| `claude_code.commit.count`, `claude_code.pull_request.count` | | |
| `claude_code.active_time.total` | s | `type`: `cli`, the time OnlyBash works; not while it waits for your answer |

Each number also has `user.id`, a random id in `~/.onlybash/telemetry-id` that
says nothing about you (delete the file for a new one), and `session.id`.

Not sent: prompts, answers, commands, file names, file contents, folder names,
your e-mail address, account and host name. A subagent of your own is `custom`
unless `OTEL_LOG_TOOL_DETAILS=1`.

## Who can turn it on

You, and the administrator with the managed settings. A project's
`.onlybash/settings.json` and `settings.local.json` can set none of these
variables, not even to turn it off: one background service works for all your
projects.

Under `"env"` in the managed settings the variables go before those of the
environment. If they set the address, a person's address for metrics alone does
not count; if they set headers, a person's headers are left out, and the address
must be in the managed settings too, so that nobody can send the administrator's
key elsewhere.

Commands, hooks, MCP servers and the status line do not get `OTEL_*`. An MCP
server that needs one names it in its own `env`.

## When the collector is away

Nothing waits for it. The numbers are kept and go out with the next export; the
log (`onlybash logs`) tells of the first failure and of the end of it. An answer
such as 400 or 401 means that sending again would not help: that part is lost.
Redirects are not followed, since the headers would go along. The proxy and
certificate variables hold here too ([network.md](network.md)).

## Differences from Claude Code

* No gRPC, Prometheus or console exporter, no traces, no `otelHeadersHelper`.
* `service.name` is `onlybash`, not `claude-code`. A dashboard that filters on it
  needs `OTEL_SERVICE_NAME=claude-code`.
* No `code_edit_tool.decision`: OnlyBash changes files with commands and has no
  edit tools that somebody could decide about. For the same reason
  `lines_of_code.count` compares the files before and after a turn. Lines that
  you change yourself meanwhile count too.
* No `user.email`, `user.account_uuid` or `organization.id`; no `skill.name`,
  `mcp_server.name` or `mcp_tool.name` on tokens and cost; no
  `active_time.total` of type `user`; no `start_type` `continue`: such a session
  is a `resume`.
* `cumulative` counts since the service started, for all conversations.

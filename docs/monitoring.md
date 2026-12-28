# Monitoring

OnlyBash can send usage metrics and events to an [OpenTelemetry](https://opentelemetry.io)
collector of your own: sessions, tokens, cost, changed lines, commits
and pull requests, and one event for each prompt, request, tool call and
decision. The variables, metrics, events and attributes have the names in
[Claude Code's documentation](https://code.claude.com/docs/en/monitoring-usage),
so a dashboard made for Claude Code works.

**It is off until you turn it on.** OnlyBash's makers get nothing, with or
without it: everything goes to the address that you set, and to no other.

## Turn it on

In the shell that starts OnlyBash, or under `"env"` in `~/.onlybash/settings.json`:

```sh
export ONLYBASH_ENABLE_TELEMETRY=1
export OTEL_METRICS_EXPORTER=otlp      # numbers
export OTEL_LOGS_EXPORTER=otlp         # events
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer KEY"   # if it needs one
onlybash restart
```

The first is always needed, and one of the next two. The background service sends, and it
reads the variables when it starts, so `onlybash restart` after a change.
`onlybash doctor` shows what is sent to which host, and says so when the running
service started with other variables than this terminal has.

| Variable | Meaning |
| --- | --- |
| `ONLYBASH_ENABLE_TELEMETRY` | `1` turns it on. `CLAUDE_CODE_ENABLE_TELEMETRY` is not read, so that a Claude Code around OnlyBash does not turn it on |
| `OTEL_METRICS_EXPORTER`, `OTEL_LOGS_EXPORTER` | `otlp` sends metrics, or events; `none` does not |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | the collector's address; `/v1/metrics` or `/v1/logs` is added. Default `http://localhost:4318` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` (default) or `http/json` |
| `OTEL_EXPORTER_OTLP_HEADERS` | `name=value,name=value`; `%20` stands for a space |
| `OTEL_EXPORTER_OTLP_COMPRESSION`, `OTEL_EXPORTER_OTLP_TIMEOUT` | `gzip`; ms for one export (10000) |
| `OTEL_EXPORTER_OTLP_METRICS_…`, `OTEL_EXPORTER_OTLP_LOGS_…` | each of the last five for metrics or for events only. `…_ENDPOINT` is then the whole address, nothing is added |
| `OTEL_METRIC_EXPORT_INTERVAL`, `OTEL_LOGS_EXPORT_INTERVAL` | ms between two exports (60000 and 5000) |
| `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE` | `delta` (default), or `cumulative`, which Prometheus wants |
| `ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS` | how long the end of the service waits for the last export (2000) |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | `service.name` (`onlybash`); attributes of your own, `team=core,cost_center=eng-1` |
| `OTEL_METRICS_INCLUDE_SESSION_ID`, `…_VERSION`, `…_ENTRYPOINT`, `…_RESOURCE_ATTRIBUTES` | which attributes each number has: yes, no, no and yes |
| `OTEL_LOG_USER_PROMPTS` | `1` sends the text of your prompts, and that of the answers too |
| `OTEL_LOG_ASSISTANT_RESPONSES` | `1` sends the text of the answers; `0` does not, whatever the line above says |
| `OTEL_LOG_TOOL_DETAILS` | `1` sends commands and other arguments of tools, their errors, and the names of your MCP servers, their tools and your own subagents. **Commands can hold passwords** |
| `ONLYBASH_OTEL_CONTENT_MAX_LENGTH` | the longest text in an event, in UTF-16 units (61440) |

## Metrics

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

## Events

They are sent as OpenTelemetry logs. `event.name` is the name below, the body is
the same with `claude_code.` before it.

| Event | Attributes |
| --- | --- |
| `user_prompt` | `prompt_length`, `prompt` and `prompt_text` (`<REDACTED>`), `delivery.mode`: `mid_turn` for one sent while OnlyBash worked |
| `api_request` | `model`, `cost_usd`, `cost_usd_micros`, `duration_ms`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_creation_tokens`, `speed`, `effort`, `query_source`, `agent.name` |
| `assistant_response` | `response_length`, `response` (`<REDACTED>`), `model`, `query_source`: an answer with text in the conversation or a subagent |
| `api_error` | `model`, `error`, `duration_ms`, `query_source`, `effort`: `error` is the kind of failure, since the provider's own text can repeat the conversation |
| `tool_decision` | `tool_name`, `tool_use_id`, `tool_source` (`builtin`, `mcp`), `decision` (`accept`, `reject`), `source` (`config`, `hook`, `user_permanent`, `user_temporary`, `user_abort`, `user_reject`), `permission_mode` |
| `tool_result` | `tool_name`, `tool_use_id`, `success`, `duration_ms`, `error_type`, `decision_type`, `decision_source`, `tool_input_size_bytes`, `tool_result_size_bytes`; nothing for a refused call |
| `permission_mode_changed` | `from_mode`, `to_mode` (manual mode is `default`) |
| `compaction` | `trigger` (`auto`, `manual`), `success`, `duration_ms`, `pre_tokens`, `post_tokens` |

Each also has `event.timestamp`, `event.sequence` (counted since the service
started), `user.id`, `session.id`, `agent_id` in a subagent, and `prompt.id`,
which is the same for all that one prompt led to, also in its subagents.

With `OTEL_LOG_TOOL_DETAILS=1` `tool_decision` and `tool_result` have
`tool_parameters`, such as the whole command, and `tool_result` has `tool_input`
(long values cut at 512 characters, about 4000 in all) and `error`.

## What is not sent

Without the variables that ask for it: prompts, answers, commands, file names,
file contents, and the names of your MCP servers, their tools (`mcp_tool`) and
your own subagents (`custom`). Never: folder names, your e-mail address, account
and host name.

`onlybash doctor` says which texts the running service sends.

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

Nothing waits for it. Numbers and events are kept and go out with the next export
(events up to 2048 or 16 MB, then the oldest are left out, which the log says); the
log (`onlybash logs`) tells of the first failure and of the end of it. An answer
such as 400 or 401 means that sending again would not help: that part is lost.
Redirects are not followed, since the headers would go along. The proxy and
certificate variables hold here too ([network.md](network.md)).

## Differences from Claude Code

* No gRPC, Prometheus or console exporter, no traces, no `otelHeadersHelper`,
  no bodies of requests (`OTEL_LOG_RAW_API_BODIES`).
* Other events than those above do not exist. `request_id`, `message.uuid`,
  `command_name`, `status_code` and `classifier_verdict` are not sent.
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

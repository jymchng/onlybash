# DeepSeek Harness (`dsh`): what OnlyBash can learn from it

Studied 2026-12-22 against OnlyBash `3c1a45e` (v0.8.107-245). Product text is
described, not copied. **V** = verified (read in the source or official page);
**R** = reported (second-hand); **P** = proven by a local probe (section 6).

## 1. What it is

**Identification.** "DeepSeek harness" is **DeepSeek Harness**, command `dsh`,
repository `deepseek-ai/deepseek-harness`. Confidence: very high. The
repository is in DeepSeek's own GitHub organisation, carries that exact name,
and its README says it is developed by DeepSeek AI (V). It was created
2026-08-13. No fallback to a community harness was needed.

| | |
| --- | --- |
| Version | latest tag `dsh-v0.3.0-rc.4` (2026-12-17, pre-release); code read at master `9e7a0955611d0ce6ad198b8b750cbb90ee1d120b` (258 commits past that tag by `git describe`) |
| Status | "developer preview", breaking changes promised; `SAFETY.md` says no security audit |
| Licence | MIT, (c) 2026 DeepSeek |
| Shape | TypeScript, about 26k files; every part (model adapter, tool registry, loop, session log) is a plugin composed by YAML "profiles" |
| Surfaces | `dsh web` (main UI), desktop, `dsh headless [--json]`, ACP and SDK over stdio. The shipped profiles include **no TUI** |

**Sources**

- `DSH/…` below = <https://github.com/deepseek-ai/deepseek-harness/tree/9e7a0955611d0ce6ad198b8b750cbb90ee1d120b>
- Releases: <https://github.com/deepseek-ai/deepseek-harness/releases>
- DeepSeek API: [thinking mode](https://api-docs.deepseek.com/guides/thinking_mode),
  [context caching](https://api-docs.deepseek.com/guides/kv_cache),
  [pricing](https://api-docs.deepseek.com/quick_start/pricing),
  [chat completions](https://api-docs.deepseek.com/api/create-chat-completion),
  [list models](https://api-docs.deepseek.com/api/list-models),
  [tool calls](https://api-docs.deepseek.com/guides/tool_calls),
  [Anthropic API](https://api-docs.deepseek.com/guides/anthropic_api)
- Secondary product, used only where dsh has no answer: **Reasonix**
  (`REA/…`), <https://github.com/esengine/DeepSeek-Reasonix> at
  `cd20bb50be3b1eac5fad0648373a158c35767ae4`, MIT, community project written
  in Go. Its README says it has been unmaintained since 2026-11-12.

## 2. Distinctive features

| Feature | Default in dsh | Source |
| --- | --- | --- |
| Reasoning kept in history and sent back on every turn | on | `DSH/packages/llm/llm-deepseek/README.md`, `src/serialize.ts` (V) |
| Compaction that replays the exact warm prefix | on | `DSH/packages/compaction/compaction-basic/README.md`, `src/summarizer.ts` (V) |
| Verbatim recent tail kept through compaction | 16% | same (V) |
| Model-free pruning of big tool results before summarising | on | `DSH/packages/compaction/compaction-tool-result-pruner/README.md` (V) |
| Invalid tool arguments: request retried before any tool runs; bad history sanitised on replay | on | `llm-deepseek/README.md`, `src/translate.ts`, `llm-retry/README.md` (V) |
| Repeated-identical-call reminder | on: 3, 5, 8 | `DSH/packages/guard/repeat-tool-reminder/README.md` (V) |
| MCP tools loaded on demand | per server | `DSH/packages/mcp/mcp-client/README.md` (V) |
| Forked subagent that reuses the parent's cached prefix | on (`subagent_fork`) | `DSH/packages/subagent/subagent-fork-in-process/README.md` (V) |
| PTC mode: tools as a TypeScript SDK called from one `run_code` tool | separate preset | `DSH/packages/core/tool-registry-ptc/README.md` (V) |
| Auto review: a model judges each call, append-only for the cache | experimental, off | `DSH/packages/experimental/auto-review/README.md` (V) |
| Resume interrupted sessions after a restart, with crash-loop protection | experimental, off | `DSH/packages/experimental/session-auto-resume/README.md` (V) |
| Every plugin README states its "Token effect" and "KV Cache effect" | convention | any package README (V) |
| Session log uploaded to DeepSeek with model requests | **on** | `DSH/docs/deepseek-llm-api-wire-extensions.md` (V) |

I found no currency budget and no peak-rate pricing in dsh (keyword search of
packages and docs, not a full audit). Reasonix has both.

### Why DeepSeek pushes this design

Official USD prices per million tokens (V, pricing page, 2026-12-22):

| | cache hit | cache miss | output | miss/hit |
| --- | --- | --- | --- | --- |
| `deepseek-flash`, off-peak | 0.003 | 0.15 | 0.60 | 50x |
| `deepseek-v4-pro`, off-peak | 0.022 | 0.66 | 1.98 | 30x |

Peak rates are double: 01:00-04:00 and 06:00-10:00 UTC, Monday to Friday,
except Chinese public holidays. A cached prefix must match a stored unit in
full; units are stored at the end of each request's input and output, at
detected common prefixes, and at intervals (V, caching guide).

## 3. Mechanics

### 3.1 Reasoning round trip

- API contract (V, thinking guide): thinking is **on by default**. When a
  request carries `tools`, the `reasoning_content` of **all** earlier assistant
  turns must be sent back, including turns without a tool call; otherwise the
  API returns **400**. Without `tools` it is ignored.
- Response fields: `message.reasoning_content` and
  `delta.reasoning_content`. On the Anthropic-format API it is a `thinking`
  block.
- Effort: `none|low|high|max`; `medium` and `xhigh` map to `high`. The switch
  is `thinking: {"type": "enabled"|"disabled"}`.
- dsh stores reasoning as a block of the assistant message, with the model id
  and signature as replay metadata, and sends it back verbatim. Invalid
  metadata drops the signature with a warning but keeps the text. Reasoning in
  user or tool messages is never sent.
- A `stop` with no content is `EMPTY_RESPONSE`, which is retried.

### 3.2 Compaction

- Trigger: `floor(min(W*0.8, W - O - 65536))`, where `W` is the context window
  and `O` the output reservation. Checked before each step. A confirmed
  overflow also triggers it, with 1 retry (`maxOverflowRetries`).
- Order: prune first, re-measure, and **skip the summary** if that was enough.
- Pruner: a tool result over 8192 code points becomes its first 4096, a
  marker, and its last 1024. It never runs below the trigger, because editing
  history breaks the cache from that point.
- The summary request is the real conversation: same system prompt, same
  tools and same messages byte for byte, plus one final user message that asks
  for the checkpoint and forbids tool calls. Only that message and the output
  are uncached. Only text is accepted; reasoning and tool calls are discarded.
- It uses the model that wrote the last answer, because another model would
  start with a cold cache.
- Newest 16% of `W - O` stays verbatim. Cuts never separate a tool call from
  its result.
- Acceptance: the framed summary must be smaller than what it replaces.
  Truncated or empty summaries fail and leave the history unchanged.
- Reasonix uses the same shape: one threshold (0.90), a tail of
  `clamp(10% of window, 32K, 96K)`, and nothing rewritten below the trigger
  (V, `REA/docs/SPEC.md` 3.6).

### 3.3 Tool-argument handling

- New reply: every tool call's arguments must parse as one JSON object. If
  not, the reply is rejected as `INVALID_TOOL_ARGUMENTS` before any tool runs,
  and retried under the normal policy (5 retries, 500 ms to 10 s, 10% jitter).
  The failed attempt never enters history.
- Old history: malformed arguments are sent as `{}`; the original stays in the
  log.
- Reasonix instead closes truncated JSON (open strings, braces, dangling
  commas), falling back to `{}` (V, `REA/internal/contract/provider/tool_args.go`).
  Guessing the end of a shell command is unsafe to **execute**.

### 3.4 Repeat reminder

- Key: tool name plus arguments with sorted keys, per agent, in memory.
- Counts 3, 5, 8: the first gives a short note, later ones name the tool and
  up to 500 characters of arguments. It never blocks.
- A different call resets it, as does a new user message. Bookkeeping tools
  are transparent; successful waiting tools end the chain. Denied calls count.
- The note is appended after the results, so the cached prefix survives.

### 3.5 On-demand MCP tools

- `toolLoading: on-demand` per server. The system prompt lists each raw tool
  name and one-line summary; the model calls `mcp__<server>__load_tools`.
- Loaded definitions then join the tools array. This keeps the prefix only on
  routes with declared support (`deepseek-flash` on the Anthropic API,
  addition-only). Elsewhere, and on `deepseek-v4-pro`, it starts a cold prefix.
- Limitation stated by dsh: loaded tools bypass its allow/deny masks.

### 3.6 Peak pricing and diagnosis (Reasonix)

- A price entry has a window: UTC offset, `[from,to)` hours, a date from which
  weekends are off-peak, and a holiday list. `NextChange` finds the next flip.
  The same quote feeds the budget gate and the display
  (V, `REA/internal/contract/pricing/window.go`, `REA/docs/LOCAL_COST_QUOTE.md`).
- Cache diagnostics hash system, tools and carried messages, and name why a
  prefix changed: `system`, `tools`, a declared rewrite, or `body_unreported`
  (V, `REA/internal/runtime/agent/cache_shape.go`).

## 4. Gap table

| Feature | OnlyBash today | Verdict |
| --- | --- | --- |
| Reasoning round trip | Dropped. No field in `internal/model/model.go:19`, `internal/runtime/transcript.go:20`, `openai.go:94-103`, `openai_stream.go`; `anthropic.go:307` keeps only text and tool_use (P) | **Missing; likely breaks DeepSeek** |
| Effort `max` | `OpenAIEffort` turns `max` into `high` (`model.go:83`) (P) | Wrong for DeepSeek |
| Warm-prefix compaction | Renders the transcript to a new plain-text request with another system prompt and no tools (`compact.go:91`, `renderForSummary`) (P) | **Missing** |
| Recent tail | `Replace` leaves the summary only (`compact.go`) | Missing |
| Prune before summary | None. `Prune` is only the tiny-context guard (`loop.go:343-350`) | Missing |
| Overflow retry | Compacts once and retries (`loop.go:379-387`) | Have it |
| Auxiliary calls metered | `meter.Add` has one call site, the main turn (`loop.go:421`). Compaction (`compact.go:91`), web answers (`tools_web.go:142`) and goal checks (`goal.go:44`) are not metered; goal checks do report their tokens | **Violates the AGENTS.md rule** |
| DeepSeek prices | From `modelPricing` or the `/models` list (`internal/server/models.go:168`); DeepSeek's documented list has no prices, so cost is 0 and `MaxBudgetUSD` cannot trip unless prices are set | **Silent gap** |
| Peak rates | `PriceSettings` has four flat rates (`settings.go:258`) | Missing |
| Cache-hit accounting | `prompt_cache_hit_tokens` read (`openai.go:132`), share shown (PRD-044) | Have it |
| Bad new tool arguments | Error result to the model (`tools.go:209`) | Adequate |
| Bad old tool arguments | Sent raw on OpenAI-format APIs (`openai.go:326`) (P); replaced by `{}` on Anthropic (`anthropic.go:248`) | Partial |
| Truncated reply | `finish_reason: length` is overwritten with `tool_use` when calls exist (`openai.go:355-358`) (P) | Hidden |
| Repeat reminder | None found | Missing |
| On-demand MCP | All schemas in every request (`tools.go:185`, `tools.go:285`, `loop.go:357`) | Missing |
| Forked subagent | Excluded by an invariant (`docs/ARCHITECTURE.md:86`) | Deliberate |
| Output spill to file | Shell output, PRD-046; MCP text is only truncated (`tools_ext.go:134`) | Partial |

## 5. Ranked candidates

### 1. Keep and replay reasoning (M)

**Value.** By DeepSeek's documentation, an OnlyBash session on its default
settings should fail with 400 on the request after the first tool call. Other
interleaved-thinking models lose their chain of thought. Not confirmed against
the live API.

**Fit.** Wire correctness; it prescribes nothing.

**Design.**

- `model.Message` and `TranscriptEntry` gain
  `reasoning {text, signature?, provider, model}`.
- Decode `reasoning_content` in both OpenAI paths and `thinking` /
  `signature_delta` in the Anthropic paths.
- Provider setting `reasoning: {"replay": "reasoning_content"|"thinking"|"none",
  "efforts": ["low","high","max"], "off": {...}}`. The DeepSeek default turns
  replay on; the general default is `none`, since strict servers may reject
  an unknown field.
- Replay only to the provider and model that produced it.
- Emit `model.reasoning` deltas; clients may collapse or ignore them.
- Count reasoning bytes in context accounting. Exclude it from
  `renderForSummary`.

**Files.** `internal/model/{model,openai,openai_stream,anthropic,anthropic_stream}.go`,
`internal/runtime/{transcript,loop}.go`, `internal/config/settings.go`,
`defaults/providers.json`, `docs/{api,configuration}.md`.

**Risks.** Old transcripts and turns from other models have no reasoning; what
DeepSeek does with those is unverified, so an explicit, reported fallback
(thinking disabled for that request) is needed. The model can edit
`transcript.json`. Signed thinking must stay byte-exact.

**Interim workaround, untested live:**
`ONLYBASH_EXTRA_BODY='{"thinking":{"type":"disabled"}}'`. It applies to every
provider.

**Tests.** An `httptest` server that returns 400 when a tool-bearing request
lacks earlier reasoning; stream and whole body; model switch; resume from disk.

### 2. Warm-prefix compaction with a verbatim tail (L; split in two)

**Value.** Input cost of summarising 400k tokens (the default threshold,
`internal/config/compact.go`), assuming a full hit:

| Model, off-peak | cold | warm |
| --- | --- | --- |
| `deepseek-v4-pro` | $0.264 | $0.0088 |
| `deepseek-flash` | $0.060 | $0.0012 |

Today's request clips entries over 24,000 bytes, so its real cold cost can be
lower. The tail also keeps exact recent work that a summary loses.

**Fit.** Same trigger and settings as today; still off with `autoCompact`.

**Design.**

- 2a (M): for the `auto` trigger, build the normal request (`systemPrompt`,
  `requestMessages`, `schemas`), append the compaction prompt as the last user
  message, and ignore any tool calls. Empty or truncated text falls back to
  today's request. The `overflow` trigger keeps today's clipped request,
  because a replay would overflow again. Meter the call.
- 2b (M): `compactKeepTokens` (default 0 at first) keeps a tail cut at a
  balanced tool boundary. `compactPruneToolResults` (opt-in) trims large old
  results first and skips the summary when enough was freed. Reject a summary
  larger than what it replaces.
- Add `cached_tokens`, `cost_usd` and `pruned_entries` to `context.compacted`.
- Manual `/compact` runs outside a run (`executor.go:768`) and needs the same
  request rebuilt. Until then it keeps today's path.

**Files.** `internal/runtime/{compact,loop,transcript,turn_context}.go`,
`internal/server/executor.go`, `internal/config/{compact,settings}.go`.

**Risks.** The model may call a tool instead of summarising. The replay needs
room for the prompt and output, so small windows need the old path. Turn
context blocks are indexed by entry and must be rebased when a tail survives.

**Tests.** Fake provider asserts that the compaction request is the previous
request plus one message; tool-call reply falls back; tail has no orphan
results; budget trips on compaction cost.

### 3. Honest cost: meter every call, know peak rates (M)

**Value.** `MaxBudgetUSD` becomes a real limit on DeepSeek. Today it can read
$0, or be wrong by 2x with flat rates.

**Fit.** Limits belong in budgets, and AGENTS.md already requires this.

**Design.**

- A metering provider wrapper, or a `Usage` return, for compaction and web
  answers; goal checks report cost to their caller.
- `modelPricing.<id>` gains `peak: {input, output, cacheRead, windows:
  [{days, from, to}], tz, holidays: []}`. Price at request start.
- `providers.json` could ship dated DeepSeek prices. This conflicts with the
  "never hardcodes model details" comment in `anthropic.go`, so the owner
  should decide; a documented settings example is the alternative.
- When `MaxBudgetUSD` is set and the price is unknown, emit
  `budget.unpriced` once and show it. Do not block.

**Files.** `internal/runtime/{meter,compact,tools_web,goal}.go`,
`internal/config/{settings,providers}.go`, `internal/model/model.go`,
`internal/server/models.go`.

**Risks.** Stale prices, holiday lists, the undocumented billing instant of a
request that crosses a boundary. Budgets may trip earlier than before.

**Tests.** Fixed clock across window edges and weekends; each auxiliary call
moves the meter; unknown price emits one event.

### 4. On-demand MCP tools with a constant tools array (M)

**Value.** Large MCP servers stop costing schema tokens on every request, and
a server that changes its tools no longer invalidates the whole prefix.

**Fit.** Opt-in per server, and it shortens the tool menu.

**Design.** Go beyond dsh, whose version changes the tools array. With
`"toolLoading": "on-demand"` in the MCP config, expose one fixed tool, `mcp`,
with `{server, tool, arguments}`; omitting `arguments` returns the schema as a
normal, append-only tool result. This works with every provider. The catalogue
of names goes in the turn context when it changes. Permission checks must use
the resolved `mcp__server__tool` name so existing rules still apply. Validate
arguments against the schema and return it on a mismatch.

**Files.** `internal/runtime/{tools,tools_ext,turn_context,permissions}.go`,
`internal/server/extensions.go`, `internal/config/mcp.go`.

**Risks.** An extra round trip, and weaker argument accuracy because the
provider no longer sees the schema natively. Keep eager loading as default.

**Tests.** Tools array is byte-identical before and after a list change; a
deny rule on the real name blocks the call; bad arguments return the schema.

### 5. Tool-call hygiene (S)

**Value.** One broken call cannot poison later requests, and stuck loops
become visible before they use up the budget.

**Design.**

- Send `{}` for malformed historical arguments in `openai.go`, as Anthropic
  already does. The transcript keeps the original.
- Preserve `length` as the stop reason; when arguments are also invalid, say
  "cut off by the output limit" in the error result. Never repair and run.
- Opt-in `repeatCallNotice: [3,5,8]`: append one factual line to the result,
  "identical call N in a row", and emit `tool.repeated`. State the fact only;
  dsh's advice on what to do next would be prescribed workflow.

**Files.** `internal/model/{openai,openai_stream}.go`,
`internal/runtime/{tools,loop}.go`, `internal/config/settings.go`.

**Risks.** Polling is legitimate; exempt `shell_output` and `session_status`.

**Tests.** Table tests on wire bodies; repeat chain reset, polling exemption.

### Suggested order

1, then 5, 3, 2a, 2b, 4. Candidate 1 is a defect fix. Candidate 3 should land
before 2 so that the savings can be measured.

## Rejected

| Idea | Reason |
| --- | --- |
| Forked subagent with parent transcript | Real cache saving, but contradicts the invariant at `docs/ARCHITECTURE.md:86`. Needs an owner decision, not a PRD by default |
| PTC / `run_code` SDK | Bash already composes commands in one call; it adds a second language runtime |
| Auto review | One extra model call per action; weak fit with "limits in sandboxes". Reconsider if another study proposes it: the append-only reviewer log is the part to copy |
| Auto-resume after restart | Useful, but `POST /v1/tasks/{id}/resume` exists and it is not tied to this brief. The crash-loop rule (ask instead of resuming if the last process died within 60 s) is worth keeping |
| Session-log upload | On by default in dsh for `deepseek.com` hosts; can include prompts, tool arguments, results and the working directory. Do not copy |
| Plugin-everything architecture | Opposite of a small single binary |
| Repairing truncated JSON and running it | Could execute half a command |
| `latest_reminder` role, Files API images | Too provider-specific |

## 6. Local probe

A throwaway Go test, applied with `go test -overlay` so nothing entered this
repository, ran the real provider and `Compact` against an `httptest` server.
No product was run and no external model was called. Observed: reasoning text
absent from the second request; `max` sent as `high`; invalid arguments
replayed unchanged; `finish_reason: length` reported as `tool_use`; the
compaction request had a different system prompt from the conversation.

## 7. Not verified

- The 400 from DeepSeek for OnlyBash itself: documented, not observed.
- How DeepSeek treats history that never had reasoning.
- Whether DeepSeek honours `max_completion_tokens`, which OnlyBash sends
  (`openai.go:38`). Its reference documents `max_tokens`.
- Actual hit rates. The savings above are arithmetic on list prices, and
  DeepSeek calls its cache best-effort.
- dsh behaviour at run time; all dsh claims come from its docs, configuration
  and source.

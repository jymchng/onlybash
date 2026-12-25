# PRD-068: On-demand MCP tools

Status: implemented · Wave: 4 · Depends on: — · Enables: —

Research: [DeepSeek harness study](../../research/deepseek-harness/README.md)
(sections 3.5 and 5.4); [Qoder study](../../research/qoder/README.md) (C5).
Finding F14 of [PRD-054](054-other-harnesses-study.md).

## Problem

Every tool of every connected MCP server is sent in full with every request.

1. `forRun` turns each server tool into an `ExternalTool` with its schema
   (`internal/server/extensions.go:69-101`), `buildTools` registers them all
   (`internal/runtime/tools.go:285`), and the loop sends all schemas each turn
   (`tools.go:185`, `loop.go:357`).
2. A few large servers can take tens of thousands of tokens of context. A
   prefix cache lowers their price, not the space they take. The size is
   already visible as the MCP part of `/context` (`tools.go:170`).
3. Tools come first in the cached prefix. When a server changes one
   description, the whole conversation is read again at full price.

There is no way to keep a server available without paying for this. The only
choice is `disabled`.

## Goal

A server marked on-demand costs its tool names until the model uses one. All
permission rules, prompts and displays work as if the tool had been called
directly.

## Non-goals

- Changing servers that are not marked. Eager loading stays the default.
- Automatic switching by size, search or ranking.
- Reaching MCP tools from `bash`.
- MCP resources and prompts.

## Design

1. **Setting.** `ServerConfig` (`internal/mcp/config.go`) gains
   `"toolLoading": "eager" | "on-demand"`; empty means eager. It works in every
   scope and in `--mcp-config`. `Validate` rejects other values.
   `onlybash mcp add --tool-loading on-demand` writes it. `mcp list`, `/mcp`
   and `GET /v1/mcp` show it.
2. **One tool for all on-demand servers.** `ExternalTool` gains `OnDemand`,
   set by `forRun`. `buildTools` does not register those tools; if there is at
   least one, it registers `mcp`:

   | Parameter | Meaning |
   | --- | --- |
   | `server` | server name, required |
   | `tool` | tool name; without it the call lists the server's tools |
   | `arguments` | object for the tool; without it the call returns the tool's description and schema |

   - `mcp {server}` returns names with the first line of each description.
   - `mcp {server, tool}` returns the full description and input schema. It
     never runs anything, also for a tool that takes no arguments.
   - `mcp {server, tool, arguments: {}}` runs the tool.

   Lists and schemas arrive as ordinary tool results: they are appended to the
   conversation, so the cached prefix survives. This works with every provider.
3. **What the model sees up front.** The description of `mcp` explains the
   three forms and lists each on-demand server with its tool names, sorted.
   The list holds at most 4 KiB. Beyond that, the servers with the longest
   lists show only a count. Descriptions and schemas are not in it, so a
   server that edits them changes no request bytes. Adding, removing or
   renaming a tool does, as today.
4. **Same tool, same rules.** One function, `resolveMCP(call)`, maps a call to
   the bound `mcp__server__tool` name and inner arguments. It accepts the
   server's raw tool name or the full model-facing name. The names must match
   exactly.
   - `permit` (`internal/runtime/permissions.go:188`) gets the resolved name
     and inner arguments, so allow, ask and deny rules, permission modes and
     "always allow" behave as for an eager tool.
   - A deny rule for a whole tool removes it from lists and schemas too, as
     `tools.go:301-313` does for registered tools. A denied tool is reported
     as unknown.
   - `tool.start` and `tool.end` carry the resolved name and inner arguments,
     so the TUI, previews and API clients need no change. They also carry
     `"via": "mcp"`. PRD-058's `PreToolUse` and `PostToolUse` receive the
     resolved name; if a hook rewrites the input, it rewrites the inner
     arguments, and permission is checked on the result.
   - The transcript keeps the real call to `mcp`, or replay would not match
     what the model wrote.
   - Listing and reading a schema need no permission. They contact no server:
     the tool list was fetched when the run connected.
5. **Check before calling.** The provider no longer guides the arguments, so
   they are checked with `checkSchema`
   (`internal/runtime/tools_structured.go:65`). A mismatch returns the error
   and the schema, and the server is not called. The check covers only the
   keywords that function knows; the server has the last word. `arguments`
   given as a string that holds a JSON object is decoded; any other string is
   an error.
6. **Unknown names.** An unknown server or tool returns the valid names. It
   never picks a near match.
7. **Shared code.** Running the tool goes through the body of `externalTool`
   (`tools_ext.go:134`), so truncation and error handling are the same.
8. **Neighbours.**
   - `cfg.ExternalTools` still holds every tool, so
     `--permission-prompt-tool` (`permissions.go:626`) works with an on-demand
     server.
   - `keepTools` (`tools.go:332`) keeps `mcp`, as it keeps `mcp__` tools.
   - PRD-066's `agent_tools` filter also covers `mcp__` names. It must be
     applied to on-demand tools by resolved name before the list is built;
     otherwise a restricted agent could reach a tool through `mcp`.
   - `schemaBytes` counts `mcp` as MCP.
   - An MCP call is never put in a parallel read-only group (PRD-047), as today.
   - Subagents build their own tools from the same configuration. They do not
     receive schemas the parent has read.

## Alternatives

- **Add loaded tools to the tools array (dsh).** Native schemas, but the array
  is at the front of the prefix, so each load discards the cache except on
  routes with special support. dsh also documents that loaded tools bypass its
  allow and deny masks.
- **Tool names in the turn context.** That block is sent again whenever the
  budget line changes, which would repeat the names many times.
- **`onlybash mcp call` from bash (Qoder C5).** Results could be piped, but it
  needs a new authenticated path to the daemon, and an allow rule for `bash`
  must not imply approval of MCP tools. It can be added later on top of
  `resolveMCP`.
- **Switch automatically above a size.** The tool list would depend on
  conditions a person cannot see. `/context` shows the size; they choose.
- **One `mcp__server` tool per server.** More schemas, no gain.

## Compatibility

- Without `toolLoading`, tools, request bytes and events do not change.
- Changing the setting takes effect at the next run and starts a new prefix
  once.
- In a shared `.mcp.json`, other clients see an unknown key. Whether each of
  them ignores it was not checked; the local scope avoids the question.
- A resumed conversation may contain direct calls to a tool that is now
  on-demand. They stay in history. A new direct call to that name is resolved
  through the same function instead of failing.

## Security

- The resolved name is computed once and used for permission, hooks, events
  and the call, so they cannot disagree.
- Names and descriptions come from the server and are untrusted text. As
  today, they reach the model. In the `mcp` description, names go through the
  same `sanitize` as `ToolName`.
- Two raw names can become equal after sanitising. Then the model must use the
  one that resolves uniquely; an ambiguous name is an error, not a guess.
- Approval of project servers (`internal/config/mcp.go:90`) is unchanged and
  comes first.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S68-1 | Only `mcp` is registered for on-demand servers; eager ones are unchanged; no server marked gives today's schemas, byte for byte | `internal/runtime/tools_mcp_test.go` |
| S68-2 | List, schema and call forms; `{}` runs, a missing `arguments` never does | same |
| S68-3 | The tools array is identical after a server edits descriptions and schemas, and after a schema was read | same |
| S68-4 | Deny, ask and allow rules on the tool, on `mcp__server` and on `mcp__server__*` give the same decision for eager and on-demand, in every permission mode | `internal/runtime/permissions_test.go` |
| S68-5 | A denied tool, or one outside `agent_tools` (PRD-066), is absent from the list and has no schema | `internal/runtime/tools_mcp_test.go` |
| S68-6 | Wrong type and missing field return the schema without a server call; a string holding an object works | same |
| S68-7 | Unknown and ambiguous names are errors; nothing is called | same |
| S68-8 | Events show the resolved name and inner arguments; the transcript shows `mcp` | same |
| S68-9 | The name list stays within 4 KiB with 1,000 tools and is the same on each build | same |
| S68-10 | Setting in each scope, `mcp add` flag, invalid value; prompt tool on an on-demand server; `--tools none` keeps `mcp` | `internal/mcp/mcp_test.go`, `cmd/onlybash/cli_mcp_test.go`, `internal/server/extensions_test.go` |

## Acceptance

- With a test server of 100 tools, the MCP part of `/context` falls by at
  least 90% when it is marked on-demand.
- S68-4 passes for every pair: no rule is weaker through `mcp`.
- A run against an in-process server lists, reads a schema and calls a tool,
  and the TUI shows the call as it shows an eager one.

## Implementation notes

Shipped as designed, in `internal/runtime/tools_mcp.go`. `resolveMCP` is a
method of the tool registry. `runToolCall` calls it on its first line and
replaces `call`, so everything after it (events, PRD-058's hooks, dispatch,
`permit`) reads the resolved name and inner arguments from `call.Name` and
`call.Arguments`. The schema check and `permit` run inside dispatch, on the
arguments as they are then, so they judge what a hook rewrote. The `mcp` tool
itself can never run a tool.

Deviations and details:

- **Hidden means covered by any deny rule**, `mcp__server` and `mcp__server__*`
  included. An eager tool under those two rules stays listed and each call is
  refused; on demand it is not listed. The decision is the same.
- **Denying `mcp`** takes all on-demand tools away, direct calls included.
- **Ambiguous names.** The manager still offers only the first of two tools with
  one safe name, as before, and now marks it. On demand only its raw name works,
  and only if that differs from the safe one.
- **The schema check comes before `permit`**, so nobody is asked about a call
  that would not be sent. It also applies to direct calls to on-demand tools.
- If even the counts exceed 4 KiB, the last servers are summed up in one line.
- Inventory goldens: `mcp` is a new built-in name, and `mcpServers{}..toolLoading` a new setting.
- **`agent_tools` (PRD-066)** was not in the tree. Its filter must be added to
  `mcpOffered`, the one place that decides which on-demand tools exist for a run.

**Since card P42** a server without `toolLoading` is no longer always eager. The tools
of all such servers together go on demand from 10% of the context window, as with
Claude Code's `ENABLE_TOOL_SEARCH=auto` (`internal/runtime/mcp_loading.go`). The alternative
"switch automatically above a size" was refused above because a person cannot see why:
`/context all` now says it, and the choice stays for a conversation.

Later, besides the list below: showing the resolved name when a subagent's
stored transcript is drawn again (it shows the call to `mcp`).

## Rollout

One PR in `internal/runtime`, `internal/mcp`, `internal/server` and
`cmd/onlybash`. Document it in `docs/skills-and-mcp.md` with the trade-off: one
or two extra round trips for the first use of a tool, and less exact arguments
than with a native schema.

**Later:** per-tool loading inside one server; saving long MCP results to a
file as PRD-046 does for `bash`; MCP calls from `bash`.

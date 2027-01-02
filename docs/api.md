# OnlyBash Agent API

Base path: `/v1`. All bodies are JSON. Errors use:

```json
{ "error": { "code": "not_found", "message": "agent not found", "request_id": "..." } }
```

When `ONLYBASH_API_TOKEN` is set, every `/v1` request must send
`Authorization: Bearer <token>`. `GET /healthz` is always unauthenticated.

A server that already answers 2048 requests, holds 4096 event streams open or
runs 2048 turns refuses the next one at once, before any effect, with
`503 {"error":{"code":"overloaded","retry_after_ms":1000}}` and `Retry-After`.
The same request can be sent again; the `onlybash` client does so for up to
30 s, and a prompt from a command such as `onlybash -p` for up to 5 minutes. `/healthz` and `/v1/runtime/…` are
always answered.

A prompt is refused in the same way, with `Retry-After: 2`, when the server is
behind: 16 or more prompts wait for their turn to start, one of them for longer
than 5 s. Turns that run go on. With an `Idempotency-Key` it is safe to send a
prompt again after any `5xx` or a broken connection. If the server had taken it
after all and it is never sent again, its task is `CANCELLED`: the server looks
every hour for such tasks that are older than 15 minutes.

## List queries

The list routes share one query grammar. Unknown parameters are ignored
(forward compatibility), but a known parameter with a bad value is
`400 invalid_request` naming it:

- `limit` is a non-negative integer, at most 1000 (0 or absent = all). A
  larger value is refused rather than silently truncated.
- `after_seq` and `wait` are non-negative integers.
- `alive`, `named`, `slim`, `count`, `roots`, `resumable`, `exact_dir`,
  `latest_per_session`, `auto` and `on_host` are `true` or `false` only.
- `order` is `asc` (the default) or `desc`.
- `project_dir` matches the folder itself or anything below it; for tasks,
  `exact_dir=true` keeps the folder itself only.
- `label=k=v` may be repeated; a later value for the same key wins.

Lists are ordered by `(created_at, id)`, ascending unless `order=desc`.
Filters are applied in the store before `limit`.

### Cursors

A full page (as many rows as `limit`) carries `next_cursor` beside the array:

```json
{"tasks": [ … ], "next_cursor": "eyJ0IjoiMjAyNi0xMi0yMVQxMDoxMToxMloiLCJpIjoidHNrXy4uLiJ9"}
```

Pass it back as `after=` to read the next page; a short page has no
`next_cursor`, so its absence is the end marker. The cursor is the base64url
of `{"t": "<created_at, RFC3339Nano>", "i": "<id>"}`; a cursor made under
`order=desc` also carries `"o": "desc"`. It is self-contained (no lookup), so
a row deleted between pages does not break the next one. A cursor made under
one order is refused (`400`) with the other. `count=true` answers
`{"count": N}` and no cursor. Event logs page with `after_seq` instead: they
are ordered by sequence number, not creation time.

### Slim projections

`slim=true` returns a defined projection rather than the full row:

| Route | `slim=true` omits |
| --- | --- |
| `GET /v1/tasks` | `result`, `execution`, `artifact_refs`, `idempotency_key` |
| `GET /v1/sessions` | `endpoint`, `capabilities`, `resources` |
| `GET /v1/agents` | `system_prompt`, `sandbox`, `execution` |

`input` and `metadata` stay on tasks: the hub shows a brief and needs
`project_dir`.

## Agent management

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/v1/agents` | Create an agent. Without a `model` it gets the provider's default; when there is none, `400` with code `no_model`, and the message says what the provider lacks and which command adds it. |
| `GET` | `/v1/agents` | List agents (`?name=`, `?label=k=v` repeated, `?auto=`, `?slim=`, `?limit=`, `?after=`, `?order=`). `auto=false` hides agents labelled `auto=true` (auto-created ones); the default, `auto=true`, lists all. |
| `GET` | `/v1/agents/{agent_id}` | Fetch an agent. |
| `PATCH` | `/v1/agents/{agent_id}` | Update fields (optimistic: send `version`). |
| `DELETE` | `/v1/agents/{agent_id}` | Delete an agent. |

```json
POST /v1/agents
{
  "name": "research-agent",
  "description": "Autonomous research agent",
  "model": "claude-sonnet-5-5",
  "provider": "anthropic",
  "runtime": "freehand",
  "capabilities": ["bash", "web_search", "document_analysis"],
  "execution": { "mode": "autonomous", "max_runtime": 3600, "max_budget": 5.0 }
}
```

An agent definition states identity and boundaries only — never a workflow.
Every `execution` field is optional; omitted or `0` limits (`max_runtime`,
`max_budget`, `max_tokens`, `max_turns`) mean unlimited. The only default
bound is `max_tool_output` (`65536` bytes). See
[configuration.md](configuration.md#limits-execution-workflow-and-safety-bounds)
for the complete inventory.

The answer to creating or changing an agent is the agent. When its `sandbox`
asks for a limit the local executor does not enforce, it also has
`"warnings": ["sandbox.memory_limit \"512m\" is not enforced by the local executor; …"]`.

`provider` names a provider defined in the server's settings (built-in or
custom; see [configuration.md](configuration.md)). Each task runs on its
agent's provider, so `PATCH /v1/agents/{id}` with `{"provider":"ollama","model":"qwen3:8b"}`
switches an agent; an empty provider means the server default.

## Models

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/models` | Every provider the server can use, with its models. |

```json
{
  "provider": "gw",
  "model": "team-large",
  "providers": [
    {
      "name": "gw", "title": "Team gateway", "active": true, "configured": true,
      "key_env": ["GATEWAY_KEY"],
      "models": ["team-large", "team-small"],
      "source": "live"
    },
    {
      "name": "chatgpt", "title": "ChatGPT subscription", "active": false, "configured": false,
      "auth": "chatgpt-oauth", "models": [], "source": "live",
      "error": "sign in first: onlybash auth login codex"
    }
  ]
}
```

OnlyBash builds in no model names. `configured` is true when the provider
has its key or sign-in; for a `local` server it also means the server
answered. `source` is `live` when the list came from the provider's
`<baseUrl>/models` (`discoverModels`), in the provider's order, and
`settings` when it came from the provider's `models` setting. Live lists
are cached for 10 minutes; `ONLYBASH_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS`
bounds each request (default 4000). `error` explains a failed discovery.
`default_model` appears only when settings name one: otherwise a new agent
gets the first model of `models`, and top-level `"model"` is that model.

**Servers on the daemon's own computer** (built-in: Ollama, LM Studio, vLLM and
llama.cpp) are looked for by themselves ([how](configuration.md#local-models)).
The answer never waits for that look: `detecting: true` says that one is under
way, so ask again in a moment. It has, for each of them:

| Field | Meaning |
| --- | --- |
| `reachable` | something listens at the address |
| `detected` | it answered as a model server; `configured` is then `true` too, unless it asks for a key (`error` says so). `models` may be empty |
| `start` | the command that starts the server |

Without `reachable` and `detected`, nobody has looked yet or detection is off. What was
found is kept for 3 minutes. `?detect=now` looks again, `?detect=off` does not
look and leaves the two out; any other value is an HTTP 400 (`detect_invalid`).
`no_vision` lists the provider's models known to take no images: its list says
so, or one said it when it refused an image in the last hour; most lists say nothing.
`no_tools` lists the models that take no tools, as OpenRouter's and Mistral's
lists say.
The settings' `availableModels` filters every list (exact ids, or prefixes
ending in `*`).

Run usage is priced from settings `modelPricing` (per provider, then top
level) or from the prices a provider publishes in `/models`; a model
without a price reports `cost_usd: 0`, and `max_budget_usd` does not bind
(`budget.unpriced` says so). `cost_usd` covers every model call of the run,
compactions and `web_fetch` answers included.

## Skills and MCP servers

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/skills` | Skills a run would get (`?project_dir=`). With `&session_id=` also those of folders below that the session has; they have `folder`. `&setting_sources=user,project` limits the list as `--setting-sources` does. `&plugin_dir=FOLDER` (repeatable) adds the plugins of `--plugin-dir`, for the per-user daemon only; `&add_dir=FOLDER` (repeatable) adds the skills of the folders of `--add-dir`, which have `added`. There `uses` says how often each skill ran: `{"since":"<time>","count":{"<name>":3}}`. |
| `GET` | `/v1/agent-definitions` | Agents defined in files (`?project_dir=`, `&plugin_dir=`, `&add_dir=`, `&setting_sources=` as above): `{"definitions":[{"name","description","scope","path","added","tools","disallowed_tools","permission_mode","model","effort","isolation","max_turns","skills","mcp_servers","memory","omit_claude_md","color","warnings"}],"problems":["<path>: <reason>"]}`. Empty on a shared server. See `docs/agents.md`. |
| `POST` | `/v1/agent-definitions/main` | Looks up the agent a new conversation is to run as: `{"name","metadata","model","provider","permission_mode"}`, with the metadata of its tasks and what it would run with otherwise. The answer has `name`, `path` and, where the agent says so, `model`, `provider`, `effort`, `permission_mode`, `initial_prompt` and `warnings`; 400 says why there is none. The first task then has the metadata `main_agent`, and the session keeps it. A server that can do this has `main_agent` in the `capabilities` of `GET /v1/runtime/info`. |
| `GET` | `/v1/mcp` | MCP servers a run would get and their live state (`?project_dir=`, `&plugin_dir=` as above); connects each startable server. `unset` names the variables of a server's entry that have no value and no default, `held_back` those that a remote server does not get. |
| `POST` | `/v1/mcp/{server}/reconnect` | The same after connecting again to that server; `all`: to those not connected. |
| `GET` | `/v1/hooks` | Command hooks configured for a folder and what was decided about them (`?project_dir=`). Read-only: approving is done on the daemon's machine with `onlybash hooks approve` or `/hooks`. |

`project_dir` is honoured only by the per-user daemon (`onlybash server
--daemon`); a shared server ignores it and reports user-level skills and
servers only. See `docs/skills-and-mcp.md`. Those of enabled plugins
(`docs/plugins.md`) have `"scope":"plugin"`, those that come with OnlyBash `"scope":"bundled"` and no `dir`; a skill also has `"plugin"`, its
plugin's name, and a single-file command (also one from `commands/`) `"file"`. The per-user daemon also reads
the task metadata `plugin_dirs`: plugin folders, one per line (`--plugin-dir`).
The task metadata `agents` is the JSON object of `--agents`; its agents go before those
of files, also for the subagents of the task. A server that reads it has `agents` in the
`capabilities` of `GET /v1/runtime/info`.

```json
GET /v1/skills?project_dir=/home/me/app
→ 200 {"skills":[{"name":"release-notes","description":"Write release notes…","dir":"/home/me/app/.claude/skills/release-notes",
        "scope":"project","source":"/home/me/app/.claude/skills","argument_hint":"[version]",
        "when_to_use":"Asked to ship.","arguments":["version"],"model":"small-model","effort":"high","paths":"docs/**","unused_fields":["license"],
        "user_invocable":true,"model_invocable":false,"mode":"user-invocable-only"}],
       "problems":["…/bad/SKILL.md: unterminated YAML frontmatter. Write a line --- below the last field"]}

GET /v1/mcp?project_dir=/home/me/app
→ 200 {"servers":[
   {"name":"files","scope":"local","transport":"stdio","target":"npx -y @modelcontextprotocol/server-filesystem .",
    "state":"connected","tools":["read_file","write_file"],"server_info":"secure-filesystem-server 0.2.0","protocol":"2025-11-25"},
   {"name":"db","scope":"project","transport":"stdio","target":"uvx my-db-server","state":"needs-approval",
    "source":"/home/me/app/.mcp.json"},
   {"name":"github","scope":"user","transport":"http","target":"https://api.githubcopilot.com/mcp/",
    "state":"failed","error":"HTTP 401 unauthorized: …"}]}
```

`tool_loading` is `on-demand` for a server so configured and absent otherwise, also when
a conversation loads its tools when needed because all are large.
A connected server has `resources` (`uri`, `name`, `description`, `mimeType`), those a
person can mention as `@name:uri`, and `prompts` (`name`, `description`, `arguments` with
`name` and `required`), which run as `/name:prompt`; at most 1,000 of each. Its
`skills` are as in `GET /v1/skills` with `"scope":"mcp"`, and `skill_problems` says why
others are left out. `tool_problems` says why the model does not get some of its tools, one line each.
Any server can have a `timeout_note`: the `timeout` of its entry does not count.
`state` is `connected`, `starting` (slower than 5 seconds: ask again), `failed`, `needs-approval`, `disabled`, `blocked` (by the settings; `error` says which) or
`idle` (approved, in an [agent file](agents.md#servers-of-its-own): it starts with that agent). `whole` is the entry of a server that waits for an approval. A project
server has an `approval_hash`, what an approval of it covers; one that changed
after its approval is `needs-approval` with the reason in `error`. A connected
server's tools reach the model as `mcp__<server>__<tool>`; the `skill` tool
loads skills (`{"name": …, "file": …, "args": …}`).

```json
GET /v1/hooks?project_dir=/home/me/app
→ 200 {"pending":1,"sources":[{"scope":"project","path":"/home/me/app/.onlybash/settings.json",
        "project":"/home/me/app","file":"settings.json","status":"not_approved",
        "hash":"sha256:…","files":{"$CLAUDE_PROJECT_DIR/check.sh":"sha256:…"},"approval_hash":"sha256:…",
        "hooks":[{"event":"PreToolUse","matcher":"Bash","type":"command","command":"$CLAUDE_PROJECT_DIR/check.sh"}]}]}
```

A source's `status` is `approved`, `not_approved`, `changed` (`changes` says
what), `denied`, `disabled`, `not_enabled` (a managed file without
`enableHooks`), `untrusted` (approved, but a project's skill or agent file in a
folder that is not trusted) or `unreadable` (`error`). Hooks in the header of a skill
or an agent file have `kind` (`skill` or `agent`) and its `name`; `"once":true` ends a
skill's hook after its first success. `pending` counts the hooks waiting
for a decision. A plugin's hooks have `"scope":"plugin"` and its id in `plugin`;
they are decided with the plugin. An http hook (`"type":"http"`) has `url`,
`header_names` (never the values) and `allowed_env_vars`; `"async":true` is a
command nobody waits for, and `"async_rewake":true` one that tells the agent when it ends with
exit code 2. `"type":"mcp_tool"` has `server`, `tool` and `input`, `"type":"prompt"` has `prompt`,
`model` and `continue_on_block`, `"type":"agent"` has `prompt` and `model`. A hook with a `state` (`invalid`, `unsupported`, `not approved`) does not run
and `problem` says why. A shared server runs no hooks and lists none.

## Sessions

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/v1/agents/{agent_id}/sessions` | Start a session (registers an endpoint). |
| `GET` | `/v1/sessions` | List sessions (`?agent_id=&machine_id=&status=&alive=&project_dir=&spawned_by=&named=&archived=&slim=&count=&limit=&after=&order=`). `slim=true` omits endpoint, capabilities and resources; `count=true` returns `{"count":N}`; `project_dir` keeps sessions whose workspace is that folder or below it; `spawned_by=<session_id>` keeps sessions that session started with `spawn_session`; `alive=true` keeps unexpired leases; `named=true` keeps sessions that have a title; `archived=true` those that are archived. |
| `GET` | `/v1/sessions/{session_id}` | Session detail incl. resource meter and `permission_mode` (set with `PATCH`, by a turn that names one, or by an approval; stored, so a restart keeps it; absent when nothing named one) and `permission_mode_at`, when it was stored (absent for a session an older version ran last). `effective_mode` is the mode its turns have with the settings counted. `skill_hooks` are the skills in use whose hooks run, and their `once` hooks that ran. `skill_folders` are the folders below the start folder whose skills it has. `pull_requests` are the addresses of the last 20 pull requests its commands opened or worked on, the latest last. `copy_of` is the session that `/fork` copied it from. |
| `GET` | `/v1/sessions/{session_id}/transcript` | Model-editable working memory: the stored file as is, with an `ETag` (`If-None-Match` → 304). `?tail=N` or `?offset=O&limit=L` return `{"entries": [...], "total": T, "offset": O}`: some entries and where the first sits; memory follows the window, not the file. A malformed file is a 400 either way. An assistant entry may hold `reasoning` (`text` or `native`, `provider`, `model`): what the model thought, kept only for providers that need it back; `model` names the model that wrote it; clients that write the transcript should keep it unchanged with its entry or leave it out. |
| `PUT` | `/v1/sessions/{session_id}/transcript` | Replace transcript (model/prune). `images_from` names the session the entries were copied from: the images they show are copied too, and the hooks of the skills in use there go on in the copy. |
| `POST` | `/v1/sessions/{session_id}/compact` | Summarise the transcript in place; body `{"instructions": "…"}` optional. With `"part": "from"` or `"up_to"` and `"prompt": n`, `"task_id"` (both as [`GET …/rewind`](#rewind) gives them) only the messages from that prompt on, or those before it; the others stay, and a rewind with `undo` and scope `summary` brings the summarised ones back. 409 while a task runs, or when the summary would not be smaller than the conversation. The result has `tokens` (what the call used), `cost_usd` (absent when the model has no known price) and `kept_entries` (messages kept word for word; absent when none). When it fails after the model replied (an empty summary, or one that is not smaller), the error object also has `usage: {"tokens": 1200, "cost_usd": 0.004}`: what the call used, with `cost_usd` absent when the model has no known price. Without `usage`, no usage is known. |
| `POST` | `/v1/sessions/{session_id}/subtasks` | Start a subagent with a copy of the conversation: body `{"task": "…", "description": "…"}`, the description being its name on screen. Works while a turn runs. `202` with `task_id`, `parent_task_id` and `agent_id`; the answer reaches the session as a task notification. In a copy without a prompt of its own (`copy_of`) it has what the last prompt of the original was sent with. `409` when there is no conversation. |
| `POST` | `/v1/sessions/{session_id}/hooks` | Say that a session ended or a person is needed, for their [hooks](configuration.md#hooks): `{"event":"SessionEnd","kind":"clear"}` (`clear`, `resume`, `prompt_input_exit`, `other`) or `{"event":"Notification","kind":"idle_prompt","message":"…"}` (`permission_prompt`, `idle_prompt`, `agent_needs_input`, `agent_completed`, `auth_success`, `auth_storage_failure`, `elicitation_dialog`, `elicitation_url_dialog`, `quota_auto_resume_fired`, `quota_auto_resume_stale`, `quota_auto_resume_disabled`) or `{"event":"DirectoryAdded","kind":"slash_command","message":"/full/path"}`. The body names no command: only approved hooks of the session's own project run. Answers after they ran, with `messages` of failed ones and `terminal_sequence` of `Notification` hooks, or at once with `"later": true` when a turn still works; `SessionEnd` then runs after it. It runs once for each time a session is used. |
| `GET` | `/v1/sessions/{session_id}/rewind` | The prompts the session can be rewound to and what their turns changed. See [Rewind](#rewind). |
| `GET` | `/v1/sessions/{session_id}/diff` | What the session, or one turn, changed, as a git patch. See [Rewind](#rewind) |
| `POST` | `/v1/sessions/{session_id}/opened` | Say with which flags a terminal opened the conversation: body `{"metadata": {…}}` as for a prompt. Those that take something away (rules, tools, settings, `--restricted` and the like) hold, beside its own, for every turn that starts there without that terminal, until the person sends a prompt. `204`; not for programs of the agent. `keeps_flags` in a session says that it is or was in the background: whoever opens it again goes on with the flags of its last prompt from a person |
| `POST` | `/v1/sessions/{session_id}/rewind` | Rewind the conversation, the project's files, or both. See [Rewind](#rewind). |
| `POST` | `/v1/sessions/{session_id}/heartbeat` | Extend the session lease. |
| `POST` | `/v1/sessions/{session_id}/pause` | Pause between turns. |
| `POST` | `/v1/sessions/{session_id}/close` | Terminate and unregister. |
| `DELETE` | `/v1/sessions/{session_id}` | Delete the session completely: cancels its running turns and their subagents, waits for them to stop (at most 10 seconds), then removes the session, its file snapshots, its tasks (subagent tasks and their sessions too), events, artifacts, checkpoints, approvals, workflow runs and its folder (transcript, workspace, memory), and stops its background shells. Also works for tasks whose session record is already gone. `204`; `404` when nothing belongs to the id. The agents hub's second `ctrl+x` calls it. `422` for a command, hook or MCP server that the daemon started (seen on Linux), unless the session has no task and no name, or only tasks with `no_session_persistence` or `no_spending`. |
| `GET` | `/v1/sessions/{session_id}/checkpoints` | Infrastructure checkpoints, newest first. Without PostgreSQL the newest 20 of each task are kept. |
| `POST` | `/v1/sessions/details` | What a list of conversations shows beside the titles: body `{"session_ids": ["…"]}`, answer `{"sessions": [{"session_id","title","title_auto","branch","background","bytes"}]}`; `bytes` is the size of the transcript, sessions that are not here are left out |
| `POST` | `/v1/sessions/search` | Find what was said: body `{"query": "…", "session_ids": ["…"]}`; with `"seen": true` only what a person sees of a prompt counts, not what the run added to it for the model. Reads the named sessions' transcripts in that order and streams one JSON object per line (`application/x-ndjson`): `{"session_id","role","text"}` for the first `user` or `assistant` line that has the phrase (case ignored, at most 240 characters around it), or the query itself when it is the address of a pull request in the session's `pull_requests`, `{"session_id","problem"}` (`unreadable`: damaged; `missing`: no transcript on this server), `{"searched":N}` as progress, and at the end `{"done":true,"searched":N,"bytes":B}`. An answer without `done` was cut off. Close the request to stop the reading (PRD-077). |
| `GET` | `/v1/sessions/{session_id}/messages/{message_id}` | Which turn read a message that was posted with an `id` (capability `messages.turn`): `200 {"id","status":"queued"}` while none has, `{"id","status":"read","task_id":"…"}` then: the turn it was posted to, or a later one when that ended without reading it; `"blocked":true` when a `UserPromptSubmit` hook kept it from the model. `404` for a message that the server does not know, or not any more. |
| `DELETE` | `/v1/sessions/{session_id}/messages` | Take back messages that a person posted and the turn has not read: `?id=` for each. `200 {"withdrawn":[…]}` names those that the turn will not read any more; one that is missing there was read, or its turn is over. `400` without an `id`. |
| `POST` | `/v1/sessions/{session_id}/shell-output` | Put a command that the person ran, with its output, into the conversation without an answer: body `{"text": "…"}`. `200 {"status":"kept"}`: it is a user entry at the end of the transcript, and the model reads it with the next prompt. `202 {"status":"queued"}`: a turn runs and reads it. `409` while a turn starts or ends: try again. `400` for empty text. `?id=` is the id under which the same output was posted to the turn before: then it is not there twice, and it stays when that turn ends without having read it. The TUI does this with what still waits when a person leaves a conversation. |
| `POST` | `/v1/sessions/{session_id}/messages` | Hand a message to the session's running turn: body `{"text": "…", "id": "optional"}`, with the arrays `file_mentions` and `named_files` for what a person typed in it (as the task metadata; used only by a server with local projects); `?task_id=` names the turn, for a session in which two run (without it the newest gets it); `?from_agent=true` says that no person wrote it: it authorizes nothing in auto mode, and neither does a message from [a program of the agent](configuration.md#programs-of-the-agent); `?shell_output=true` that it is a command which the person ran, with its output: it becomes a user entry of its own. The turn reads it at its next tool boundary (after the current tool results, before the next model call), and a turn cannot finish while messages wait. `202 {"id","status":"queued"}`; an `id` that the turn has already is not queued twice. `409` when no turn, or not that one, is running (send it as a task); `400` for empty text. A turn that fails or is cancelled drops what it never read, so clients resend those. Clients post all queued prompts here on send now (`ctrl+x ctrl+s`), then background the task's foreground shell with `/v1/tasks/{id}/background`, so the turn is never cancelled. |

The per-user daemon saves agents, sessions, tasks and events to
`~/.onlybash/daemon/state.json` and reloads them when it starts, so session
and task ids stay valid across `onlybash restart`. A task that was not
terminal when the daemon stopped comes back `FAILED` with
`error` = "The OnlyBash daemon stopped while this turn ran (…)", or how the
daemon ended and its log when it crashed or was killed, and its session
`stopped`. The task is not started again. Its event stream ends with a
`task.failed` whose data has `"interrupted": true`; its sequence is at least
10,000 above the last stored one, so a client that resumes after an event the
crash lost still gets it, and `partial_output` is the answer it was writing. A
task whose own end is in the event log keeps that end. A new task is saved at once.

A run that panics fails only its own task, also with `"interrupted": true`; a
tool that panics returns an error to the model; a request that panics answers
`500` with the code `internal_error`. Each message names the crash log. Stored `model.delta` events of finished tasks are not kept.

A task runs on its agent's `provider` and `model`, not the daemon's active
provider, as the settings files define it when the turn starts. When that
provider cannot be used, the task fails with what it lacks and the command that
adds it (`anthropic has no API key. Store one: …`), or with `provider "NAME" is
not defined in FILE. Define it there: …`.

A provider's refusal and a failed connection are the task's `error` as
sentences: what is wrong (with the HTTP status), what to do, and
`NAME says: ` with the provider's own message. An API key in that message is
replaced by `[API key]`.

## Tasks

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/v1/agents/{agent_id}/tasks` | Submit a task; returns `202` with `task_id`. The server sets the metadata `from_program` when [a program of the agent](configuration.md#programs-of-the-agent) sent it, or when the request has the header `X-OnlyBash-Program`; a client's own value is dropped. |
| `GET` | `/v1/tasks` | List tasks (`?agent_id=&session_id=&state=&parent_task_id=&project_dir=&exact_dir=&roots=&resumable=&latest_per_session=&slim=&limit=&after=&order=`). `project_dir` keeps tasks whose metadata `project_dir` is that folder or below; `exact_dir=true` leaves out the folders below; `roots=true` keeps top-level tasks only; `resumable=true` keeps what `onlybash --resume` lists: top-level tasks that belong to a session and were not run with `no_session_persistence`; `latest_per_session=true` keeps the newest task of each session after the other filters; `parent_task_id` narrows to a task's subagents; `slim=true` omits result, execution, artifact_refs and idempotency_key. |
| `GET` | `/v1/tasks/{task_id}` | Task state and metadata. |
| `GET` | `/v1/tasks/{task_id}/events` | Event log (`?after_seq=&limit=`). |
| `GET` | `/v1/tasks/{task_id}/events/stream` | SSE live progress stream (`?after_seq=<n>`, or the `Last-Event-ID` header). |
| `GET` | `/v1/tasks/{task_id}/result` | Final result, or `409` while running. |
| `POST` | `/v1/tasks/{task_id}/cancel` | Request cancellation. The task moves to `CANCELLED` and the run stops; every client watching it sees `task.cancelled`. The TUI's Esc and ctrl+c call it, so stopping a turn is recorded on the server rather than only in the terminal that stopped it. For the `Interrupt` [hooks](configuration.md#hooks) `?via=terminal` names the conversation's own terminal, and `reason` is `stop` (the default), `permission_denied`, `rewind` or `other`; with `exit` none run. |
| `POST` | `/v1/tasks/{task_id}/resume` | Resume from latest checkpoint: `202`, or `409` when the task has finished or is running, in this server or in another one on the same database. A run that ends, or a server that stops cleanly, lets go of its tasks at once. Only after a crash, on Postgres, does a task answer `409` until the dead server's lease on it lapses (`ONLYBASH_LEASE_TTL`, default 30s); then it resumes. |
| `GET` | `/v1/tasks/{task_id}/artifacts` | Artifacts produced by the task. |
| `GET` | `/v1/tasks/{task_id}/subagents` | Child tasks spawned by this task (`?limit=&after=&order=`), or `404` if unknown. Answered from the store's parent index where available. |

The event log of a task on the per-user daemon is the session's own
append-only file, `$ONLYBASH_DATA_DIR/sessions/<id>/events.jsonl`. Stream
frames are retained as a bounded tail per task; when `after_seq` is below the
retained window the response starts with one synthetic `events.gap` event
(`data.requested_after`, `data.oldest_seq`). It is never stored and has no
`event_id`.

The `task` tool takes `agent_id`, `input` and an optional `description` (a 3-5
word label shown to the operator). It returns at once: see
[Subagent lifecycle events](#subagent-lifecycle-events).

`/v1/tasks/{task_id}/subagents` returns every task whose `parent_task_id` is
the given task — the children an agent created through the `task` tool. A task
with no children returns `{"subagents":[]}`.

```json
GET /v1/tasks/tsk_parent/subagents
→ 200 {"subagents":[{"task_id":"tsk_child","parent_task_id":"tsk_parent","agent_id":"agt_child","state":"RUNNING","input":"research X"}]}
```

A task's event stream that closes without a terminal event was cut off: the task can still be running, and the client opens the stream again. Provider failure diagnostics appear in `task.failed` and the task's `error` field.

Submission accepts `Idempotency-Key` (any text that is new for each turn). A
request with one can be sent again after a lost connection, a timeout or a 5xx:
the turn starts once, and the answer names it. A key that was used for another
text, agent or conversation is refused with 409 `conflict`. Without a key it is not known
whether a request whose answer was lost was carried out. When the store does not
answer within 20 s, the reply to a request with a key is 503 `overloaded` with
`retry_after_ms`; one without a key waits longer. The terminal,
`onlybash -p`, `run` and `msg` send a key of their own and repeat a request whose
connection broke for up to 15 s.

`metadata.project_dir` (an absolute directory) names the project the task works
on: on the per-user daemon the run gets that project's skills, MCP servers,
and Markdown memory, and delegated children inherit its project context.
A child in its own worktree uses memory scoped to that checkout. Shared
servers omit local Markdown memory. A task input of the form `/<skill> [args]`
runs a user-invocable skill: the model receives the skill's instructions in
place of the line. When a command in the skill may not run, or fails, the task
fails before a model is asked.

```json
POST /v1/agents/{agent_id}/tasks
{ "input": "Compare vision-language models released in 2026", "execution": { "mode": "adaptive" } }
→ 202 { "task_id": "tsk_...", "state": "ACCEPTED" }
```

Learned project notes are available to the model through `auto_memory` on
the per-user daemon. A successful write emits the existing task event
`memory.updated` with `data.action: "auto_memory_save"`. The event carries
neither the notes nor their path. The transcript endpoints continue to
operate on the session transcript.

## Rewind

Each top-level turn in a project folder has its files recorded before and
after it (settings `fileSnapshots`, PRD-059).

`GET /v1/sessions/{session_id}/rewind`:

```json
{"prompts": [{"n": 1, "task_id": "tsk_…", "text": "fix the parser", "files": 3,
              "insertions": 42, "deletions": 17, "can_restore_files": true}],
 "can_undo": false, "summaries": true, "undo_summary": false}
```

`GET /v1/sessions/{session_id}/diff` is what the kept turns changed together, and with
`?task_id=tsk_…` what one did: `{"patch": "diff --git …"}`, at most 2 MiB (`"cut": true` when its
last files are missing), or a `reason` why there is none. Of a turn that still runs it is what the
files are now; `behind: true` says that this turn is missing, since its files could not be looked at in time. `sizes` has the bytes of the binary
files by name, and `withheld` the names in the patch that a `Read` rule under `deny` or `ask` is
about, all of them when the rules cannot be read (`rules_asked: true` says that they were asked for); the patch itself has their lines.

`summaries`: a part can be summarised (`POST …/compact`). `undo_summary`: the last
thing to undo is such a summary, not a restore of files.

`text` is cut to 200 characters. `can_restore_files: false` comes with a
`reason`. `unfinished: true`: the turn was cut short, as when the daemon was
killed, so what it changed is not known (`files` is 0); its files can be put back
all the same. `files_off` says why no snapshots are taken for the session at all.
Prompts from before `/branch`, `/compact` or this version, and messages sent
during a turn, have no `task_id`.

With `?whole=true` the prompts are those of the whole conversation: the messages kept from before a
summary (`/compact`, a full context or a part) stand in its place, `entries` holds them all, and such a prompt has
`"summarized": true`. `n` counts differently then, so `POST …/compact` with a `part` wants `"whole": true` too, and
`409` says that the prompt is summarised already. The newest 32 MB are kept.

`POST /v1/sessions/{session_id}/rewind`:

| Field | Meaning |
| --- | --- |
| `task_id` | The prompt to go back to before (required unless `undo`), also one from before a summary |
| `prompt` | With `scope` `conversation`, for a prompt without a task: its `n` with `?whole=true` |
| `scope` | `conversation`, `files` or `both`; `summary` with `undo` |
| `dry_run` | Say what would happen; nothing is written |
| `on_conflict` | `refuse` (default), `skip` (restore the rest) or `force` |
| `expected_tree` | The `tree` of a dry run: refused when a file it would touch changed since |
| `undo` | `true` takes the last restore of files back; no `task_id`. Undoing an undo restores again. With scope `summary` it puts the messages back that the last summary of a part stands for; `conversation` is then `restored`, and `409` says that there is none |

```json
{"scope": "both", "conversation": "cut",
 "files": {"dry_run": false, "restored": ["a.txt"], "deleted": ["new.txt"],
           "skipped": [], "failed": [], "conflicts": [],
           "not_covered": [{"path": "data.bin", "reason": "too_large"}], "tree": "…"}}
```

Paths are relative to the project folder. `conversation` is `cut`,
`unchanged`, or `new_session` when the first prompt was named: nothing would be
left, so the transcript stays and the client starts a new session. With `both`,
files go first; the transcript is cut only when none of them `failed`. A
transcript that could not be cut after that is reported in
`conversation_error`.

A conflict is `{"path", "reason", "can_force"}`. `edited_since`,
`edited_between_turns`, `shared_turn` and `unfinished_turn` can be forced.
`old_content_missing`, `ignored_before`, `not_captured`, `symlinked_folder`,
`too_large`, `unreadable`, `not_regular` and `nested_repository` cannot: such
files are always left as they are.

`409` codes: `rewind_conflict` (with `conflicts` and `tree`, nothing was
written), `session_busy` (a turn runs in the session), `project_busy` (another
conversation or agent runs in the project), `files_unavailable` (no snapshot to
restore from; the message says why). `404` for a prompt the transcript does not
have.

## Session titles

`PATCH /v1/sessions/{session_id}` accepts an optional boolean `background`. A true value keeps the session visible in the agents hub between tasks. Clients can set its title in the same request, and `copy_of`, the session that this one is a copy of: `/tasks` there lists it. `copy_of` without `background` is for a copy that the person goes on in (`/branch`, `--fork-session`): the session then also has `"branched": true`, and `/tasks` does not list it.

`{"pinned": true}` keeps a session on top of the agents hub and from being
deleted for its age.

`{"archived": true}` hides a session in the list of `--resume` and from
`--continue`, and `false` shows it again, as does a task submitted to it. Nothing
is deleted. Sessions carry `archived` when it is set.

`PATCH /v1/sessions/{session_id}` with `{"title":"tests run"}` renames a
session (the hub's ctrl+r); `""` clears it. Sessions carry `title` when set.
`title_auto` says that it was made from the first prompt, `branch` is the git branch of its folder at the last turn. The task metadata
`"title": "true"` asks for that ([Titles](tui.md#titles)).
`{"permission_mode":"plan"}` changes the session's permission mode
(shift+tab); a running turn follows it from its next tool call. Generated workflow phase tasks inherit that session choice rather than resetting it from older execution settings; a change made while a workflow run is active overrides that run's phase mode ceilings (a mode set before the run starts still respects them), and managed restrictions still apply.
`{"model":"gpt-6-luna","provider":"gw"}` stores the model and provider the
session's future turns run on (the TUI's `/model` choice); an empty string
falls back to the session's agent. The session's stored model wins over its
agent's for its turns, compaction and goal checks, so it survives reattach and
a daemon restart. A change of model runs the approved `PreModelSwitch` and
`PostModelSwitch` [hooks](configuration.md#hooks); `"source"` (`command`, `picker`, else
`sdk`) is for them. A hook that refuses it gives `409` with the code
`model_switch_blocked`; one that wants a yes `model_switch_ask`, and then the same request
with `"confirmed": true` goes through. `"question"` is a question of the client's own: it
comes back the same way, unless a hook allows the switch or has its own. `hook_messages` in the answer is what they have to say.
Any of these fields may be sent; none is `400`, an unknown
mode or unknown provider is `400`.

## Questions beside a conversation

`POST /v1/sessions/{session_id}/aside` with `{"kind":"suggestion"}` asks the
conversation's model for the prompt the person is likely to send next, and with
`{"kind":"recap"}` for a recap of at most 400 characters:
`200 {"text":"run the tests","cost_usd":0.0012}` (`cost_usd` is absent when the
model has no known price). The question goes at the end of the last request, which
the provider has in its prompt cache; nothing is added to the conversation.
`text` may be empty: the model had nothing to suggest.

The daemon keeps that request only for a turn whose metadata has
`"aside": "true"`, until the next turn starts or the cache's time is over, and for the
16 newest conversations. When it does not ask the model, `skipped` says why:
`cold` (no such request, or, for a suggestion, nothing of it is cached), `plan` (plan
mode, suggestion), `short` (fewer than two answered prompts, or three for a recap),
`changed` (the conversation was rewound or compacted since) or `again` (this turn was
recapped already). Another `kind` is `400`.

## Goals (`/goal`)

`POST /v1/sessions/{session_id}/goal/check` with `{"goal":"<condition>"}`
asks the session agent's model, given the tail of the session transcript,
whether the condition is met: `200 {"met":false,"reason":"No test run is
shown.","tokens":812,"cost_usd":0.0031}` (`cost_usd` is absent when the
model has no known price). `"limit":true` beside `met` says that only a limit in the
condition's own words ended it, `"impossible":true` that nothing the agent can do would
meet it. The transcript is only read. The TUI calls it after
each turn while a `/goal` is set and starts the next turn with the reason
until it is met. `502 provider_away` says that the model's provider failed in a way
that ends by itself: the check is worth sending again later.

The goal itself is stored on the session, so every terminal showing the
session (`onlybash attach`, the agents hub, `--resume`) sees it and can clear
it. `GET /v1/sessions/{session_id}` returns it as `goal` (absent when none):

```json
{"condition":"tests pass","status":"active|checking|paused","driver":"tui_3f9a…",
 "turns":2,"tokens":18120,"set_at":"2026-12-13T04:29:09Z","updated_at":"2026-12-13T04:31:40Z"}
```

| Method | Path | Description |
| --- | --- | --- |
| `PUT` | `/v1/sessions/{session_id}/goal` | Set or replace the goal. `condition` is required (at most 8000 characters, trimmed); `status` defaults to `active`; `set_at` defaults to now. `200` with the stored goal. |
| `PATCH` | `/v1/sessions/{session_id}/goal` | Update the progress (`status`, `turns`, `tokens`) of the stored goal. `409 conflict` when there is none or its `condition` or `driver` differs: it was cleared or replaced, and the caller stops. It never recreates a goal. |
| `DELETE` | `/v1/sessions/{session_id}/goal` | Clear the goal. `204`, also when none was set. |

`driver` names the client that runs the check-and-continue loop (the TUI
that set the goal). It stores the goal once with `PUT`, then reports
progress with `PATCH`, and before each check reads the session: a goal gone
or replaced there means another terminal cleared it, and the loop stops.

With `"hand_over":true` in a `PUT` or `PATCH` the server drives the goal from then on, and its
`driver` is `server` (no client may name that itself). Each turn of the session, whoever started it,
then ends with a check and goes on with the reason until the goal is met, cannot be met, or is
cleared or replaced; an idle session gets a turn (metadata `wake`: `goal`), in its own permission mode
and with the flags of the person's last one. The goal pauses when the session is neither in the
background nor open in a terminal, when a turn is cancelled, after eight answers in a row without a tool call,
and when the provider fails other than for a while (a try after 30 s, 2 and 5 minutes). The next prompt
of a person takes it up again; one of a program of the agent, a message or another conversation does not.
It survives a restart of the server. An older server refuses the field (`400`).

A limit per turn (`max_turns`, a budget) counts anew for each of these turns, so the only limit of the whole is
one in the condition's own words, also with no terminal open. While a goal is active its next turn runs in the
session's own mode, also after a message from an agent in a stricter one.

## Workflow runs (`/goal-max`)

PRD-024. A session without a run sees no phase tool, phase
prompt or workflow event.

| Route | Does |
| --- | --- |
| `GET /v1/workflows` | Registered workflows: `name`, `description`, `phases` |
| `POST /v1/sessions/{id}/workflows` | Start a run: `{"workflow":"goal_flow","intent":"…","goals":["…"],"skip_clarify":false,"settings":{…}}`; `settings` are the flags that its phases run with, as the `metadata` of a prompt, and without them those of the last prompt count; a goal is a string or `{"text","check":{"command","timeout_seconds"}}`; `Idempotency-Key` honoured; `409 workflow_run_active` when the session already has an active run |
| `GET /v1/sessions/{id}/workflows?state=running,paused` | The session's runs, newest first |
| `GET /v1/workflow-runs?session_id=&state=` | Every session's runs, newest first (PRD-026; `onlybash goal-max list`) |
| `GET /v1/workflow-runs/{run_id}` | The run record (above) |
| `GET /v1/workflow-runs/{run_id}/events?after_seq=<n>&limit=<n>&wait=<s>` | The run's `workflow.*` and `goal.*` events, long-polled |
| `POST /v1/workflow-runs/{run_id}/pause` · `/resume` · `/cancel` | Pause lets the running phase task finish; resume runs the same phase again; cancel keeps the goal list |
| `GET /v1/workflow-runs/{run_id}/goals` | The goal list; `ETag` is its revision |
| `POST /v1/workflow-runs/{run_id}/goals` | Add a goal (`text`, optional 0-based `index` and `check`); `If-Match: <revision>` required (`428 if_match_required` without it) |
| `PATCH /v1/workflow-runs/{run_id}/goals/{goal_id}` | Edit a goal's text; `If-Match` required |
| `POST /v1/workflow-runs/{run_id}/goals/{goal_id}/{op}` | `move` (`index`), `postpone`, `skip`, `delete`, `bring_forward` (`reason`); `If-Match` required |
| `PUT /v1/workflow-runs/{run_id}/goals/{goal_id}/check` | Set or replace an unfinished goal's check: `{"command":"go test ./x","timeout_seconds":300}`; `If-Match` required |
| `DELETE /v1/workflow-runs/{run_id}/goals/{goal_id}/check` | Remove it (with none, nothing changes and `receipt` is null); `If-Match` required |

**Checks** (PRD-064). A goal with a `check` becomes `verified` only when that
shell command exits 0; the daemon runs it when the model calls `verify_goal`,
in the project folder, with the permissions, prompts and sandbox a `bash`
call of the session has. `command` is 1 to 4,096 characters, `timeout_seconds`
1 to 1,800 (default 300; `BASH_MAX_TIMEOUT_MS` still caps it); anything else
is `400 check_invalid`. A goal shows `check` (`command`, `timeout_seconds`,
`source`: `person` for a check that came through the API, `model` for one the
model gave a goal it created) and, after a run, `check_result`: `outcome`
(`passed`, `failed`, `not_run`), `exit_code`, `output_tail` (the last 4 KB),
`reason` (why it did not run), `duration_ms`, `at`, and the consecutive
counts `failed` and `not_run`. A `source` in a request is refused. Changing a
check while it runs discards that result; pausing or cancelling the run stops
the command. The receipt of a goal skipped or deleted with the person's check
not passed has `had_person_check: true`.

With `ONLYBASH_DISABLE_GOAL_FLOW` set, the start route answers
`403 goal_flow_disabled`; reads, steering and goal operations of existing
runs still work (PRD-026). Settings `goalFlow` (see `docs/configuration.md`)
set the run's attempt budget, per-phase models, goal-list limits and
whether clarify is skipped; a start's own `skip_clarify` still turns it on.
A start whose `settings` carry `"goal_flow_headless":"true"` (what
`onlybash -p --goal-max` sends) offers its phases no `ask_user_question`
and never parks an approval. `"goal_flow_mode":"…"` beside it is the
permission mode of its phases alone: the conversation keeps its own. With `"no_session_persistence":"true"` a pause
answers `409 workflow_run_not_kept`: the client deletes the session when the
run stops.

A stale `If-Match` answers `409 revision_conflict`; a run another daemon drives answers `409 goal_owner_conflict`, a finished one `409 workflow_run_finished`. Every goal
operation answers the new revision and a mutation receipt. A person's change
during a phase reaches the running phase turn at its next tool boundary, as
a `[goal-flow] The person changed the goal list …` message, the way a
message typed during a turn does. A control of the active goal ends the
running phase turn and is applied at the boundary (PRD-021).

`workflow.completed` and `workflow.failed` carry `phase_tasks`, the run's
count of phase turns.

The session's control socket answers `{"op":"workflow"}` with the active
run: `workflow_run_id`, `workflow`, `state`, `pause_reason`, `intent`,
`phase`, `attempt`, `goal_index` (1-based, 0 outside a goal), `goal_count`
and `verified`. It is read-only; changes go through the HTTP API.

A clean daemon stop pauses running runs (`daemon_stopped`) and releases its
claim on paused and failed runs, so the next daemon adopts them at once and
`resume` works there. A running daemon also takes over, on its lease-renewal
tick, any run whose owner's lease has lapsed (a crashed daemon).

## Background shells

The `bash` tool takes Claude Code's `description` (5-10 words) and
`run_in_background` (`background` is still accepted). A background command
returns at once with a `shell_id` and keeps running after the turn; the agent
reads it with `shell_output` (`shell_id`, optional `block` + `timeout_seconds`
to wait for the end) and stops it with `kill_shell`, which also stops a running subagent that the same
conversation started, with what that one started, and refuses any other. A foreground command can
be moved to the background while the turn waits on it. When a background shell
ends, the session's next turn starts with a `<task-notification>` naming it.
Shells live in the server, per session, and stop when it does. A foreground
command is listed only while it runs: when it ends, its result is in the turn
and the server drops its log.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/sessions/{session_id}/shells` | `{"shells":[{"id":"sh_…","session_id":…,"task_id":…,"tool_call_id":…,"command":…,"description":…,"state":"running\|completed\|failed\|killed","background":true,"exit_code":0,"started_at":…,"ended_at":…,"elapsed_ms":1200,"notified":false,"wake_held":true}]}` `elapsed_ms` is how long it ran, or runs so far, also when the clock was set in between; the agents of a `workflow` have it as well. With `notify_on` (PRD-065) a shell also has `notify_on`, `matches` and `pending_notice`. `mcp`: a call to an MCP server that went on in the background. `monitor`: the plugin whose monitor it is. `wake_held`: the agent hears of this end with the session's next prompt only; no turn starts for it. |
| `GET` | `/v1/sessions/{session_id}/team-tasks` | The task list the conversation shares with its agents: `{"tasks":[{"id":"1","subject":…,"status":"pending\|in_progress\|completed","owner":…,"blocked_by":["2"]}]}`; `blocked_by` has only unfinished tasks. Empty while agent teams are off. The notice `team.tasks` says that it changed. |
| `GET` | `/v1/shells/{shell_id}` | One shell, with `output` (stdout and stderr interleaved, last 1 MiB), `output_bytes` (written so far) and `output_path` (complete output, when it outgrew the result). `?offset=N[&max_bytes=M]` returns only the output written since byte N, with `next_offset` and `gap` (output before it was dropped from the 1 MiB log). |
| `POST` | `/v1/shells/{shell_id}/kill` | Stop it; the next turn hears "stopped by the user". |
| `POST` | `/v1/shells/{shell_id}/pause`, `/resume` | For the run of a [workflow](workflows.md): end it to go on later, and start a run that goes on from it (the answer is the new shell). `409` when it still runs, finished, or went on already. |
| `POST` | `/v1/shells/{shell_id}/agents/{agent}/restart` | Have a running agent of a workflow begin again. |
| `POST` | `/v1/shells/{shell_id}/save` | Keep a workflow's script: `{"project": true}` in the project, else in the person's own folder; `"overwrite": true` replaces another one. Answer: `path`, and `exists: true` when another is there and nothing was saved. |
| `POST` | `/v1/tasks/{task_id}/background` | Move the shells the task's turn waits on to the background (`ctrl+b`, and send now `ctrl+x ctrl+s` so the turn reaches its next tool boundary): `{"backgrounded":1}`. The shell keeps running; the waiting tool returns "manually backgrounded". |

## Cleanup

`GET /v1/cleanup` lists what the next cleanup deletes (setting
`cleanupPeriodDays`) and deletes nothing: `days` (0: nothing is ever deleted),
`waiting` (why nothing is deleted at the moment), `before` (what was last used
earlier goes), `sessions`, the conversations that are as old (`session_id`,
`name`, `last_used`, and `kept`, the reason, for one that stays), and `prompts`,
the number of typed prompts that leave the input history.

## Purge

Only the per-user daemon has these. `GET /v1/purge?path=/abs/folder` lists what is
kept about a project and deletes nothing (`?all=1` instead of `path`: about every
project; its `path` is `*`): `path` (links resolved), `items` (`id`,
`kind`: `conversation`, `memory`, `prompts`, `trust` or `hooks`, `what`, `dir`,
`last_used`, and `problem` for one that cannot be deleted), `running` (the sessions
that work or are open; `problem` says how) and `stays` (sentences about what is not
deleted). `POST /v1/purge` with `{"path":…,"items":["ses_…",…]}` (or
`{"all":true,"items":…}`) deletes the items named, as far as they are still in the list, and answers with these; `problem` is
why one stays. While something is `running` it deletes nothing and answers 409; so do both for `/`, a
folder above the home folder and OnlyBash's own. A `POST` from a command, hook or MCP
server that the daemon started gets 422 (seen on Linux). See
[Deleting what is kept about a project](configuration.md#deleting-what-is-kept-about-a-project).

## Spending

`GET /v1/spending?days=7&project=DIR` is what every conversation spent in the last days (1 to
3660, today included, by the server's calendar), deleted ones included (PRD-078):
with `days=all` since the first day, where `from` is empty, `days` is 0 and `by_day`
has months. `project` counts one project alone, named by a folder in it; the answer
then has `project`. With `activity=1` it has `activity` too: every day with a reply since the first one, oldest first, each
with `day` and `tokens`, whatever `days` says. The answer has `days`, `from`, `to`, `total`, and the lists `by_day` (newest first), `by_project`
and `by_model` (most expensive first; one entry for each model of each `provider`,
which is absent for what was spent before it was kept), and `by_conversation`: the ten most expensive,
each with `session_id`, `project`, its title as `name` (or else the first words of its first prompt) and, when it is
gone, `deleted: true`. Each entry has `name`, `tokens`,
`input_tokens` (uncached), `output_tokens`, `cache_read_tokens`,
`cache_write_tokens`, `cost_usd` and `unpriced_tokens`: the tokens of replies whose
model had no known price, which `cost_usd` leaves out. It is `null` when none had
one. `GET /v1/spending?conversation=ID` counts one conversation on all days: the answer
has `conversation` and `total`, and the lists are `null`. (`resources` of a session does not say it: what was used there stays 0.) Task metadata `aside_of` with a
conversation's id, on a task with `no_session_persistence`, has its cost counted there.

The `task.failed` and `task.cancelled` that a run sends when it ends have `tokens`
and `cost_usd`, as `task.completed` has: such a turn is paid for too. An ended task has the same figures of its own run in `spent`, without `name`.
`others_usd` there is what subagents, `/compact`, goal checks, `/btw` and `/recap` of the conversation
cost since its turn before.

## Schedules

Prompts the per-user daemon starts by itself (PRD-063); 404
`schedules_unavailable` on any other server.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/schedules` | `{"schedules":[…]}`, this machine's, oldest first |
| `POST` | `/v1/schedules` | `prompt`; one of `at` (RFC 3339, or local `2026-12-24 09:00`), `every_seconds` (at least 60), `daily` (`09:00`), `weekly` (`mon,wed 09:00`); `project_dir` or `session_id`; optional `name`, `model`, `effort` (`low`, `medium`, `high`, `xhigh` or `max`; no other word), `permission_mode`, `isolation`, `max_turns`, `max_runtime` (seconds), `max_budget` (USD), `expires` (a date or `never`; 30 days by default). 201 with the schedule and its `next_times`; 422 when invalid or when 50 have not ended. `?dry_run=true` answers the same and saves nothing |
| `GET` | `/v1/schedules/{id}` | `status` (`active`, `paused`, `ended`), `status_reason`, `next_at`, `expires_at` and the newest 20 `runs`: `slot`, `missed`, `session_id`, `task_id`, `outcome` (`claimed`, `running`, `completed`, `failed`, `cancelled`, `interrupted`), `reason`, `shells` left running |
| `DELETE` | `/v1/schedules/{id}` | 204; the sessions it made stay |
| `POST` | `/v1/schedules/{id}/pause`, `/resume`, `/run` | `resume` goes on from the next slot to come; `run` starts one now and leaves `next_at` alone. 409 when the schedule has ended, or its run or session is busy |

A run's task has the metadata `schedule_id`.

A schedule with `reminder` was made by the model of the session `session_id`:
`set`, or `wake` for the next turn of a `/loop` that sets its own pace or of a watch of `/steward`. It runs only
while the session is open (`status_reason` says when it is not), does not count among the 50, and is removed after its last
run. Its tasks also have the metadata `reminder`. With `mode_ceiling` they run in no looser permission mode than that, and
with `skills_grant_nothing` the `allowed-tools` of a skill allow nothing in them: the limits of the turn that made it. No
request can set these fields.

## Approvals

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/approvals` | List approvals (`?task_id=&state=`). |
| `POST` | `/v1/approvals/{approval_id}/decision` | `{"decision":"approved","by":"user"}`. |
| `POST` | `/v1/approvals/{approval_id}/hold` | Lift the time limit of a question that has `timeout_seconds`; `409` once decided. |
| `GET` | `/v1/sessions/{session_id}/blocks` | What auto mode blocked, the hosts the sandbox refused (`tool` is `network`, `detail` the host) and the paths that `sandbox.filesystem.ask` closed to a command (`path`; `write`, `session_only` and `why` say how), newest first: `id`, `tool`, `detail`, `reason`, `refusal` (the reason of auto mode in parts, as in `tool.end`), `at`, `approvable`; for one of a subagent that ended also its name (`agent`) and folder (`dir`). `subagent.finished` has their number (`blocked`). |
| `POST` | `/v1/sessions/{session_id}/blocks/{block_id}/approve` | Let that exact action run once, or with `{"always":true}` for the session. A host or a path: for the session, or with `always` in the user's settings; `409` when not `approvable`, or for `always` with `session_only`. |
| `POST` | `/v1/approvals/{approval_id}/answer` | Answer a question: `{"answers":{"<question>":"<answer>"},"by":"user"}`. |

A task in `WAITING_FOR_APPROVAL` resumes on approval and fails on denial.

Two task metadata keys decide who answers a permission request:

* `prompt_user = "true"` is set by the server on a delegated child of an
  interactive task (`interactive`) or of another `prompt_user` child. The
  child still has no `ask_user_question` tool, but its permission prompts
  are asked of the person: the question is recorded on the child's own task
  as a `kind: question` approval with a `question.asked` event, the task
  goes `WAITING_FOR_APPROVAL`, and `/v1/approvals/{id}/answer` (or a
  denial) resumes it. The TUI finds these through its subagent poll and
  shows them titled with the agent (`Bash command · @writer`).
* `unattended = "true"` is set by `--bg`, by `spawn_session`, on background
  subagents and on turns that a message started: auto mode then never asks about
  repeated blocks.
* A turn that a message started (`message_from`) takes `interactive`,
  `prompt_user` and `no_approval_queue` from the session's newest turn that a
  client submitted, so it asks where that one would have.
* `no_approval_queue = "true"` is set by the onlybash client (TUI and
  print mode) and copied to every child. Such a task gets no approval gate:
  an action that needs permission is asked of the person when someone can
  be asked, and otherwise refused with the reason (auto mode's "blocked
  because it could be destructive…", or "nobody can be asked here"), instead
  of waiting in a queue that no onlybash command decides until the run's
  time limit. API tasks without it keep the gate and their approval policy.

### Questions (`ask_user_question`)

A task submitted with `metadata.interactive = "true"` (the TUI sets it; a
delegated child never has it) gets the `ask_user_question` tool, Claude Code's
AskUserQuestion: 1-4 questions, each with a `header` (≤ 12 characters), 2-4
`options` (`label`, `description`) and `multiSelect`. When the agent asks, the
server records an approval with `"kind":"question"` and the `questions`, moves
the task to `WAITING_FOR_APPROVAL`, and emits:

```text
question.asked     {"approval_id":"apr_…","questions":[{"question":"Which library?","header":"Library",
                    "options":[{"label":"React","description":"…"}],"multiSelect":false}]}
question.answered  {"approval_id":"apr_…","answers":{"Which library?":"React"}}   or  {"declined":true}
```

`POST /v1/approvals/{id}/answer` answers every question (an answer may be an
option's label, several labels joined with ", ", or the user's own words);
a missing answer is `400`, an approval already decided `409`: of several clients that
answer at the same time, one is taken. The same holds for a decision. With `"by": "timeout"`
a client answers for a person who is away: answers may then be missing, and the model
reads that the user did not answer in time. Declining is the
`denied` decision. The model reads `User has answered your questions:
"Which library?"="React". You can now continue with the user's answers in
mind.`, or a "declined" error.

The same dialog carries the runtime's permission prompts and plan
approvals, marked by the question's `kind`: `"permission"` (options `Yes`,
`Yes, and don't ask again …`, `No, and tell OnlyBash what to do differently
(esc)`) and `"plan"` (from `exit_plan_mode`). Questions the agent asks have no
`kind`.

The answer to a `"plan"` question may have `plan`, the plan as the person changed it,
which is then the one approved or commented on, and, with the first option, `clear_context`:
`{"answers":{…},"plan":"1. …","clear_context":true}`. `clear_context` ends the turn: the client
starts a new session with the plan as its prompt. `plan_comments` are the person's comments on
lines of that plan, each with the line's number from 1 and its text:
`{"answers":{…},"plan_comments":[{"line":2,"quote":"2. test it","text":"with the race detector"}]}`.
They reach the model with any answer; with `No, keep planning` it revises the plan at once instead of
waiting. All three are `400` with other questions. `question.answered` has them as
`answers[" plan"]`, `answers[" clear"]` and `answers[" comments"]`, the last as the text the model reads.

An option has `"scope"` when the runtime knows how far it goes: `"once"` allows this one
action, `"no"` refuses it. Without it the choice lasts longer ("don't ask again", another
mode), needs the person's computer (opening a link), or its reach is not known; the
[browser UI](web.md) then does not offer it.

An option of a permission prompt with `"comment":true` (the first, which allows
this one action, and the last, which refuses it) takes a comment with the
answer: `{"answers":{…},"comment":"use tabs"}`. With any other answer a comment
is `400`; a daemon older than this field marks no option and refuses it. After
"Yes" the tool's result has the comment in `user_comment`; after "No…" it is
the reason in the result's `error`, and the turn goes on. "No…" without a
comment, or declining, stops the turn. An answer in the user's own words counts
as "No" with that comment. `question.answered` has it as `answers.comment`, and
the call's `tool.end` as `comment`.

A question of an MCP server (`"kind":"mcp_server"`, its name in `from`) may have a `url`:
what the server wants the person to open. Show all of it, and open it only when the
answer is `Open the link`; the daemon opens nothing. An option with `"selected":true` of a
`multiSelect` question is marked from the start.

The first question of a tool call has its `tool_call_id` as `tool_use_id`.

A question may have a `timeout_seconds`: the one auto mode asks after three
blocks in a row (`action: "auto_mode_block"`) has 120. When it runs out the
approval is `expired`, `question.answered` carries `{"expired":true}` and the
action stays blocked.

### Permission modes

`execution.permission_mode` on a task (or a session's mode set with
`PATCH /v1/sessions/{id}`) is Claude Code's permission mode, by OnlyBash's
or Claude Code's name (`default` is `manual`). Empty is the settings'
`permissions.defaultMode`, else `auto`; anything else is `400`.
`GET /v1/sessions/{id}` reports the session's current mode as
`permission_mode`, so a terminal that attaches keeps it. The mode is stored with
the session: a daemon that restarts, or is killed, runs the session in the same
one. Versions that did not store it leave the last turn's mode, and that one
counts, except `bypassPermissions`: it may have been left since, so such a
session continues in `manual`. While the mode cannot be read, `manual` applies.

A change applies at once, also when the store is slow or refuses. The answer
then has `permission_mode_unsaved`, a sentence for the person, and a turn whose
own mode could not be stored sends the event `permission.unsaved` (`mode`,
`message`). The server tries again until the mode is stored and does not exit
for idleness before that. A mode that allows less than the one before it is
noted first, as an empty file `SESSION@MODE` in the folder `modes` of the data
directory: a server that is killed, or whose store still has the looser mode,
comes back with the stricter of the two. The note is gone when the store has
the mode. Versions up to 0.8.205 do not read these notes, and neither does a
server with another data directory that uses the same PostgreSQL database.

A stop does not wait for the store either. `POST /v1/tasks/{task_id}/cancel`
stops a turn that runs in this server, and the cancel or pause of a workflow run
stops that, also when the store refuses or does not answer within 2 s. The
answer then has `unsaved`, a sentence for the person, and the server stores the
stop later. A stopped workflow run is noted in the folder `stops` like a mode,
so the server after a kill does not go on with it.
A change sends `session.changed` on `GET /v1/events/stream`.

| Mode | File edits | Commands | Web / MCP |
| --- | --- | --- | --- |
| `auto` | run | risky ones refused with a reason, repeated ones asked (the approval policy still applies) | run |
| `manual` | ask | ask unless read-only (`ls`, `git status`, `grep` …) | ask |
| `acceptEdits` | run | ask unless read-only or `mkdir`/`touch`/`cp`/`mv` | ask |
| `plan` | refused | read-only ones run, known changes are refused, others go to auto mode's judge or are asked ([Plan mode](configuration.md#plan-mode)) | web runs, MCP asks |
| `dontAsk` | refused | refused unless read-only (and no `ask` rule names it) | refused |
| `bypassPermissions` | run | run | run (`ask` rules still prompt) |

An `rm` or `rmdir` on the home folder, the disk or the working folder is asked
about in `auto`, `manual`, `acceptEdits` and `bypassPermissions`, whatever the
rules allow, and refused in `plan` and `dontAsk` ([which commands](configuration.md#dangerous-removals)).
The question has `action: "critical_removal"`, as has its approval in a task with
a queue, and the options `Yes, this once` and `No, …`; only the exact first label
approves. A task with metadata `unattended: "true"` (set by `--bg` and on background
subagents) is refused instead; `skip_critical_rm: "true"` turns the question off in
bypass mode.

The settings' `permissions` rules apply on top of the mode, in every run: a
`deny` rule refuses (bypass included) with the rule in the tool result, an
`ask` rule prompts (bypass included; where nobody can answer the call is refused
and the result names the rule), an `allow` rule runs without a
prompt (plan mode still refuses changes; in `dontAsk` it is the only way
through). `Read(path)` and `Edit(path)` rules in `deny` and `ask` also apply to a `bash` command that names the file, as far as it can be [recognised](configuration.md#what-path-rules-see-in-a-command).
`disableBypassPermissionsMode` / `disableAutoMode` (`"disable"`) run those
modes as `manual`. See [configuration.md](configuration.md#permissions).

A question of an MCP server ([more](skills-and-mcp.md#questions-of-a-server)) has
`kind:"mcp_server"` and the server's name in `from`; its texts are the server's. With
`closed:true` only the options are answers. Declining it does not end the turn. When the
server's call ends first, `question.answered` has `withdrawn:true`.

"Ask" is a `question.asked` with `kind:"permission"`. On the per-user daemon it
may have the option `Yes, and don't ask again in this project`, whose
`description` shows the rule and the file it is saved in; `permission.saved`
(`rule`, `file`, and `error` when it failed) follows. "Don't ask again … this session"
lasts for the session: for edits it switches the session to `acceptEdits`;
for commands it covers the program (and subcommand, e.g. `git push`), but not
options that may run a program or write a file, or exactly the line when it
has one ([more](configuration.md#permissions)); for web fetches the host. Where nobody can answer (no interactive client, a
subagent) the approval gate decides, or the action is refused. In `plan`
the metadata `dont_ask_plan: "true"` says that the person was in `dontAsk` mode before, so nobody is asked.
The agent gets `exit_plan_mode`; approving the plan switches the session to
`acceptEdits` or `manual`, or back to `auto` or `bypassPermissions` when the agent came from
there with `enter_plan_mode`, and emits `permission.mode {"mode":"…"}`.
Subagents inherit the parent session's mode.

With the command sandbox on, a `bash` call with `unsandboxed` asks to run outside
it (PRD-061; [who decides](configuration.md#leaving-the-sandbox)). The question
has `action: "bash_unsandboxed"`, as has its approval, and the options
`Yes, this once` and `No, …`; only the exact first label approves. Without an
interactive client it is an approval with that action when the task has a queue.

`403 only_the_person` answers a request that decides for the person and comes
from [a program of the agent](configuration.md#programs-of-the-agent): on an
approval, a blocked action, a looser `permission_mode`, the `model`, `provider` or `copy_of`
of a conversation, the model of its agent, a goal, a workflow, a
rewind, the transcript or the output of a `!` command in a conversation that is
not the program's own, and on creating, resuming or running a schedule.

`403 looser_mode` answers what such a program sends to a turn that runs in a
looser mode than the conversation it works for, and a subtask that it asks for
in a conversation in a looser mode. A turn that it starts in the person's
conversation is in no looser mode than its own one, nor is a turn that follows because
a background command ended, until the person writes, nor is the turn for its `task.submit` or
the conversation for its `task.delegation.request` on the fabric. A conversation
that programs began takes nothing (`403 looser_mode`) from one that speaks in a
stricter mode than it does, except a turn, after which it speaks in that mode.

Of the `metadata` of a prompt that such a program sends to a conversation that its own one did not begin, only
[what allows nothing](configuration.md#programs-of-the-agent) counts. The answer to the request names the rest in `left_out`, by flag
or else by key, as `["--allowedTools", "--settings permissions.allow"]`, and so does the task's metadata, a line each.
`restricted`, `bare`, `safe_mode` and `setting_sources` are refused there (`422`) unless the conversation has the same.
Who asked for a turn and who gets its answer (`message_from`, `spawned_by_…`, `amp_…`) such a program cannot say in any conversation.

## Artifacts

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/v1/artifacts` | Register an artifact reference. |
| `GET` | `/v1/artifacts/{artifact_id}` | Artifact metadata. |

## Fabric / discovery

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/fabric/sessions` | Live registry view (local + cluster). Each session carries its `machine_id` and `consuming`: whether this server consumes its inbox (PRD-014). Mirrors of sessions on other hosts are not endpoints and are not listed. |
| `POST` | `/v1/fabric/messages` | Send an AMP message (location-transparent). The server signs it for the caller it authenticated: any `auth` the client sent is dropped, `source.machine_id` becomes this server's machine and `source.principal` becomes `api-token` (or `local` without a token), and the envelope is signed with `ONLYBASH_FABRIC_KEYS` when set. A destination with only `machine_id` goes to that machine's inbox. Answers 202 `{message_id}`. [A program of the agent](configuration.md#programs-of-the-agent) can send only what asks for something: `health.ping`, `task.submit`, `task.cancel`, `session.close`, `task.delegation.request` and `task.delegation.cancel`; `403 not_sent` answers everything else. Its `source.session_id` and `payload.origin.session_id` become the conversation it works for. See `docs/protocol.md`, "Inbox consumers". |

## System

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness + component status. |
| `GET` | `/v1/runtime/info` | Runtime config, model, transport, executor; `api_version`, `machine_id`, `capabilities[]` for remote hosts; `retries`, how often a failed model request is sent again (`requests`, `streams`, `max_wait_ms`). Capability `session_wake` (PRD-065): the server itself starts a turn when an idle interactive session's background work ends (a task with metadata `wake` = `shell`, `output`, `agent` or `session`), so clients must not; a wake input an older client still submits becomes that task, or answers with the session's newest task. The per-user daemon adds `unsaved` (`reason`, `remedy`: a conversation is in memory only and would be lost with the daemon), `build_id` (a hash of its binary), `running_tasks` and `background_shells`, and with active schedules `active_schedules` and `next_schedule_at`. |
| `GET` | `/v1/runtime/caller` | `{"from_program"}`: whether a command, a hook or an MCP server that OnlyBash runs started the program that asks. The commands that decide something for good ask it. |
| `POST` | `/v1/runtime/handover` | Per-user daemon only (404 elsewhere): exit once no task and no background shell runs, so the next client starts its newer binary. 202 `{"status": "draining", "already_requested", "running_tasks", "background_shells", "retry_after_ms"}`. Until then it takes new work as always (capability `handover.open`; without it, up to v0.8.207, a daemon refuses new work from the request on). In the moment in which it ends, `POST /v1/agents/{id}/tasks`, `POST /v1/tasks/{id}/resume`, `POST /v1/sessions/{id}/workflows` and `POST /v1/workflow-runs/{id}/resume` answer `503 {"error":{"code":"daemon_handover","retry_after_ms":2000}}` with `Retry-After`: send them again to the next daemon. `ONLYBASH_HANDOVER_MAX_WAIT` ends background shells that still run after that time; the default is to wait for them. |

The per-user daemon (`onlybash server --daemon`) serves this same API on a
random loopback port and requires `Authorization: Bearer <~/.onlybash/daemon/control.key>`
on every `/v1` route. Clients find it through `~/.onlybash/daemon.lock`.

## Event types

`task.accepted`, `task.started`, `turn.start`, `model.delta`, `tool.start`,
`tool.end`, `memory.updated`, `todo.updated`, `artifact.created`,
`approval.required`, `permission.saved`, `task.checkpoint`, `task.completed`, `task.failed`,
`task.cancelled`, `run.waiting`, `run.waited`, `goal.checked`, `model.fallback`, `model.restart`, `model.retry`, `model.waiting`, `model.reasoning_off`, `model.effort_off`, `model.effort_limited`, `model.learned`, `skill.model`, `auto_mode.check`, `budget.unpriced`, `budget.warning`, `storage.failed`, `permission.unsaved`, `review.scope`, `prompt.files`, `instructions.imports`, `instructions.cut`, `context.usage`, `context.compacting`, `context.compacted`, `context.compact_failed`, `tool.output`, `tool.repeated`,
`subagent.started`, `subagent.progress`, `subagent.finished`, `user.message`,
`session.spawned`, `session.notice_delivered`, `sandbox.unenforced`, `sandbox.escalation`, `sandbox.host_refused` (`host`, once per turn), `sandbox.path_closed` (`path`),
`snapshot.waiting`, `snapshot.failed`, `skill.command`,
`hook.started`, `hook.finished`, `hook.missed`, `hooks.withheld`, `monitor.started`, `session.titled` (`title`, given by a hook; a generated title comes as the notification `session.changed`), `session.worktree` (`folder` it works in now, `worktree` when that is one, `message`), `settings.switches_off`.

With settings `sandbox.mode` on (PRD-060) a task on the local executor fails
before any command runs when the sandbox cannot be enforced, or when its agent
sets `cpu_limit`, `memory_limit` or `pids_limit`; `error` says why.

`sandbox.unenforced` is recorded once per task when the agent itself sets
`cpu_limit`, `memory_limit` or `pids_limit` and runs on the local executor,
which does not enforce them:
`{"executor":"local","limits":[{"name":"memory_limit","value":"512m"}]}`.
The run goes on. The server's default limits are not reported.

`sandbox.escalation` records each decision about a command outside the sandbox:
`{"tool_call_id","command","justification","outcome":"approved|refused","decided_by":"person|rule|queue|hook|policy|none"}`
(`policy`: the mode, the settings or nobody to ask; `none`: the prompt failed).
`tool.end` and the shell list carry `"unsandboxed": true` for a command that ran
outside.

`model.delta` (`{"text","turn"}`) is emitted as the provider generates the
text (Anthropic, OpenAI-compatible chat completions with `stream: true`,
ChatGPT/Codex), batched to at most one event per 96 bytes or 30 ms (the first words of an answer at once, the batch after them after 60 ms); a
provider that does not stream gets its text in 96-byte events after the
call. Concatenated, a turn's deltas equal the assistant text.
With a `MessageDisplay` hook an event can also have `display`: show it in place
of `text` (`""` shows nothing). `text` stays what the model wrote.
`model.restart` (`{"turn"}`) says a broken stream is being sent again (or
the turn retried or fell back to another model) after some of its text was
streamed: clients drop that call's streamed text, and the retry streams it
afresh.

`todo.updated` says the agent recorded a `todo_write` list. `todos` is the
full list (`content`, `status` — `pending`, `in_progress` or `completed` —
and `activeForm`), `count` and `completed` are totals, and `in_progress`
names the current item. Each call replaces the list whole; clients draw it
in place.

`user.message` says the turn read messages posted to
`/v1/sessions/{id}/messages`: `ids` and `texts`, in order; `typed_ids` are
those that a person wrote. With `blocked:
true` a `UserPromptSubmit` hook refused the message (`reason`): it was
dropped and the model did not see it.

A turn that fails, is cancelled or ends with a declined question does not read
what still waits. A client sends its own messages again, as a task. For a message
that no client will send again the server starts a turn, or lets it wait for the
next one when the turn was cancelled: one posted with `?from_agent=true`
(`&from=` names the sender and becomes that turn's `message_from`), and one with
`?stays=true`, a person's prompt whose terminal does not wait (that turn has the
metadata `late_message`). `POST /v1/sessions/{session_id}/messages/leave?id=…`
(`204`) says that the terminal which posted these messages leaves: they count as
posted with `?stays=true`.

`hook.started` and `hook.finished` (`event`, `source`, `command`,
`tool_call_id` for a tool's hook) surround one hook (of an async one only the second is sent, when it starts). `hook.finished`
adds `duration_ms`, `exit_code`, `message` (the hook's `systemMessage`, or why a
session event's or an http hook failed, with `failed: true` for the latter) and
`outcome`: `ok`, `async`, `block`, `allow`, `ask`, `error`, `timeout`, `bad_output`,
`invalid`, `cancelled`, or `cap_reached` when a `Stop` hook kept the run going
too often. `terminal_sequence` is a checked `terminalSequence`, for the terminal that shows the conversation;
check it again before you write it. The rest of a hook's output is not in the events.
`hook.missed` (`event`, `source`, `name`, `why`) says that a hook of the managed settings gave no answer that counts, because
it could not be started, took too long or printed JSON that cannot be used, and that the run goes on without it. The conversation and `onlybash run`
show it as a line, `-p` on stderr.
`hooks.withheld` (`file`, `count`, `reason`: a source `status`) says hooks did
not run: one per file as a run starts (for a skill's file when it is first used, with `kind`
and `how`, the command that changes it), and one with `command` when a script
changed during the run. A denied or disabled file is not reported.

`monitor.started` (`plugin`, `name`, `description`, `shell_id`) says that a plugin's
[monitor](plugins.md#monitors) runs beside the conversation; with `error` it does not.

`settings.switches_off` (`message`) says that switches such as `webTools` are off
because a settings file cannot be read, or that commands run without the
[sandbox](configuration.md#command-sandbox) because there is none. It comes once in a session for each
problem.

`prompt.files` says what came of the files mentioned in the prompt: `files`, a
line for each, such as `Read docs/note.txt (12 lines)`; the line of one that did
not go along starts with `Not read `. The contents are not in it. `user.message` has the same `files` for the messages it reports.

`instructions.imports` comes once at the start of a run whose instruction files
import files with `@path`: `files`, each with `path`, `named` (as written), `from`
(the importing file) and either `tokens` (estimated) or `not_loaded`, the reason.

`instructions.cut` comes at the start of a run in which instruction files do not reach
the model whole: `files`, each with `path`, `bytes` (its size) and either `loaded_bytes`,
how much of its start was loaded, or `not_loaded`, the reason.

`context.usage` follows each model call: `context_tokens` (the provider's
count of the context, with what the cache read and stored), `autocompact_tokens` (the threshold) and
`breakdown`, estimated tokens by category (`system_prompt`, `tools`,
`mcp_tools`, `messages`) computed from sizes. `input_tokens`,
`cache_read_tokens` and `cache_write_tokens` are that request's prompt
tokens as the provider billed them (uncached, read from the prompt cache,
written to it), `output_tokens` its answer and `context_window` the model's window,
absent when the provider does not say; the TUI's `/usage` sums them into the share read from cache.
`provider` (the agent's, may be empty), `model` (the one that answered) and
`effort` (the level asked for, may be empty) say whose cache that is; `mcp_on_demand` is `true` when MCP tools were sent by name;
`effort_refused` is `true` when the provider takes no level for the model, and `effort_used` is
the lower level that it took instead of a refused one.

`context.compacting` (`trigger`, `context_tokens`) says that a summary is being made;
`context.compact_failed` (`trigger`, `error`) that it did not work and the conversation
stays as it was. `context.compacted` says the conversation was replaced by a summary:
`trigger` (`auto` or `overflow`), `tokens_before`, `tokens_after`,
`autocompact_tokens`, `method` (`warm` when the summary came from a request
that reuses the cached prompt, else `text`), `kept_entries` (recent messages
kept word for word) and what it used: `input_tokens` (uncached),
`cached_tokens` and `cost_usd` (absent when the model has no known price). A
warm attempt that failed is included in those three. After `overflow` the
request is sent again; when it is still too long, the task fails with the
provider's words, which name the limit, and with what was tried.

`goal.checked` (`goal`, `met`, `limit`, `impossible`, `idle`, `reason`, `turns`, `elapsed_ms`) is a check within
a run: a task with the metadata `goal` does not end before one says that its goal is met or cannot be,
and goes on with the reason after each other; `idle` says that it ended because the last answers used no tool (`onlybash -p "/goal …"`). `kept` marks a check of a goal that the server drives
(`hand_over`, above); `turns` and `elapsed_ms` then count since it was set. A subagent does not get it.

`run.waiting` (`count`) says that a run which has answered has waited five seconds
for its background agents and workflows; only for a turn with
`await_background_agents`. `run.waited` (`stopped`, their names, and `after_ms`) says
that the run stopped them after the time in the task's metadata `background_wait_ms`
(none or `0`: it waits as long as they take); `stopped_background_tasks` of its
`task.completed` has the names, too. When they had it go on, `earlier_results` of its
`task.completed` has the answers before the last one, and `ttft_ms` is how long the
first reply took.

`model.waiting` (`turn`, `silent_ms`, `left_ms`, `again`, `local`) says that the
provider has sent nothing for 20 seconds: `left_ms` until the request is given up,
`again` whether it is then sent again, `another_model` whether a fallback model is
asked instead, `local` whether the provider is on this
computer. With `over` = `true` that has ended, because data came or the request ended.

`model.retry` (`turn`, `attempt`, `max_attempts`, `delay_ms`, `status`,
`reason`, `retry_after_ms`, `host`, `sign_in`) says a model request is waiting to be sent again:
the provider refused it with 429, 408, a 5xx or 529 (`status`, with the
provider's error type and message in `reason`), the connection failed
(`status` 0), or its response stream broke (`status` 0, `reason` starting
"response stream interrupted"). With `sign_in`, a line that
the command `awsAuthRefresh` or `gcpAuthRefresh` prints, the request waits for a person to sign in to the
cloud. `attempt` 0 with `status` 429: the request has not been sent, because the provider limits the rate and
others wait before it. When no answer began within the request timeout,
`waited_ms` is that time. `retry_after_ms` is the wait the provider
asked for (`Retry-After`, or for a 429 its rate-limit reset headers or the words of the refusal), 0 when it named
none, and `host` is the server that was asked, empty for a broken stream. Waits back off from 1 s to 32 s with jitter, honour the provider's
wait, and stop after `ONLYBASH_MAX_RETRIES`+1 attempts (default 10) or
`ONLYBASH_MAX_RETRY_WAIT_MS` of waiting (default 5 minutes); a provider that
asks for more than is left fails at once, saying how long it asks to wait (the log and `onlybash doctor` name the variable). So does an error whose own
code is final, such as ChatGPT's `usage_limit_reached` (also with HTTP 429) or
`invalid_request_error` in a stream; the text of a stream's error decides only
when it has neither a code nor a status.

`skill.model` (`skill`, `asked`, `model`) says that this turn runs on the model
that a skill typed as `/name` asks for. With `problem` it does not: `model` is then
the conversation's.

`model.effort_off` (`turn`, `provider`, `model`, `effort`) says the provider
refused the request because of its effort level and was asked again without
one; once per provider and model while the daemon runs. With `reason` `level` it refused only this level: `used` is the
one it took instead (absent: none), `takes` are those its refusal named; once per conversation. With `limit` in either, no
level was sent though `maxEffortLevel` is set, and the model's default may be above it. With `reason` `limit` nothing was
refused: `maxEffortLevel` (`limit`) keeps out a level that is not one of the known ones, and the request had `used`.

`model.effort_limited` (`turn`, `model`, `effort`, `limit`) says that
`ONLYBASH_EXTRA_BODY` has an effort above the model's `maxEffortLevel`, or one
that is no level, and that it is not sent; once per conversation while the
daemon runs.

`model.learned` (`turn`, `kind`, `provider`, `model`) says what a refusal of the
provider said about the model, once a day for each thing: `output_limit` (`limit`
tokens in one reply), `no_images`, `no_temperature`, `no_output_limit`, `other_api` (`api` names it),
each with `until`, the time after which it is tried again; and `credit_limit`
(`limit` tokens are paid for), for this request only.

`model.reasoning_off` (`turn`, `missing`) says the provider needs its earlier
reasoning back and `missing` assistant messages have none (they were written
by an older version, by another provider or through the `transcript` tool),
so thinking is turned off for these requests (a provider's `reasoning.off`
setting). It is sent once per run. Reasoning itself is never in an event.

`review.scope` says what a `/code-review`, `/security-review` or `/simplify` looks at, before
the model is asked: `command`, `what` (words for a person), `files` (in the
diff), `untracked` (new files outside it), `diff_bytes`, `limit_bytes`, and
`left_out` with up to five `left_out_names` for the files that did not fit. `rules` are the `REVIEW.md` files that count, read from the branch `rules_from`,
and `rules_left_out` those that did not fit; `reused` is what counts from an earlier `/code-review`. A
review without changes sends no such event: the task completes with a sentence
as its output and no model call.

`skill.command` (`skill`, `command`, `exit_code`, `duration_ms`; `not_run` in place of the last two when a hook refused it, `hook_failed` when a hook gave no answer) says that a command
in a skill ran while the skill was loaded
([Commands in a skill](skills-and-mcp.md#commands-in-a-skill)).

`budget.unpriced` (`model`, `max_cost`) says the run has a dollar budget but
`model` has no known price, so its spend is not counted and the budget cannot
end the run. It is sent once per run and model; the run goes on.

`auto_mode.check` is one request of [auto mode's judge](configuration.md#auto-mode): `tool`, `model`, `duration_ms`,
`tokens`, `decision` (`allow`, `block`, or `none` with an `error`) and the `rule` that blocked.
`budget.warning` says that 80% of a limit is used up: of the dollars (`used_cost`,
`max_cost`, `session`), the tokens (`used_tokens`, `max_tokens`) or the time
(`elapsed_sec`, `max_runtime`) of the run. `session` is true when the dollars are
the conversation's (`defaultSessionBudgetUsd`), false when they are the run's own.
It is sent once for each limit, after a reply, to clients only: the model does not
see it. When a subagent or workflow
spends the 80%, it is still an event of the run that has the budget, perhaps after
that run's end.

`storage.failed` (`reason`, `remedy`: plain words, such as "the disk is full"
and "free some space") says the server cannot save the conversation now. The
run goes on in memory; the server tries again every five seconds and needs no
restart. It is sent once per session while that lasts, to a top-level run.
Until all is saved the per-user daemon counts one more in `running_tasks` and
does not exit by itself, and `GET /v1/sessions/{id}/transcript` answers from
memory, without an `ETag`.

`snapshot.waiting` (`when`: `before`) says a turn has waited 2 s for a file
snapshot and still waits. The snapshot after a turn is taken once
`task.completed` was sent: `/rewind`, `/diff` and the next turn's first tool
call wait for it. `snapshot.failed` (`reason`) says the project's files could
not be saved, so `/rewind` cannot put this turn's files back; the turn goes on.
With `turn`: `last` it is about the turn before. It is sent once per project and reason while the
server runs.

`tool.repeated` (`tool`, `count`, `turn`) says the model made the same call
(tool and arguments) `count` times in a row. It is only sent at the counts in
the `repeatCallNotice` setting (off by default), and the call's result then
has `"repeat_notice": "identical call 3 in a row"`. A different call or a
user message starts over; `shell_output` and `session_status` are not counted.

A reply that reaches the output limit can end inside a tool call. That call
does not run: its result is the error "the arguments for bash were cut off by
the output limit; the call did not run". Whole calls in the same reply run.

`tool.output` (`tool_call_id`, `shell_id`, `tail`, `total_bytes`) carries
the newest lines of a running foreground `bash` call: at most 8 lines of 240
runes from the last 2 KiB of output, escape sequences removed and `\r`
progress lines collapsed, sent at most every 250 ms and once more when the
command ends if there is output not sent yet, before its `tool.end`. A command
without new visible output sends none. It is not kept: a new event of a call
replaces the one before it, so a client that connects or reconnects gets the
newest one of a running command and `seq` has gaps where the others were. The
last one of a finished call goes too, a few calls later (in the per-user
daemon's session log, with its `tool.end`). Clients draw it under the running row; the result is unchanged.

Tool calls of one turn that only read and need no approval — `view_image`,
`web_fetch`, `web_search`, read-only `bash` commands (the same classifier the
permission modes use), `session_status` reads and non-blocking
`shell_output`, and MCP tools with `readOnlyHint` — run side by side when two or more are next to each other,
at most `ONLYBASH_TOOL_CONCURRENCY` (default 8) at a time. Any other call is a
barrier: it waits for the calls before it and runs alone. Results and
transcript entries stay in call order; `tool.start`/`tool.end` of concurrent
calls interleave.

A `bash` result over the tool output cap keeps its beginning (40 %) and end
(60 %), cut at line boundaries, with
`... [stdout truncated: N of M bytes omitted from the middle; …] ...` between
them. When the command's output outgrew the result, the complete output
(stdout and stderr interleaved, up to `ONLYBASH_TOOL_OUTPUT_SPILL_MAX`) is kept
in `tool-output/<shell id>.log` in the session's state folder and the result
names it in `output_path`; the `view_image` tool may open that folder, read-only.

The `view_image` tool shows the model a picture, a PDF file or a notebook. Its transcript entry, like that
of a prompt with pasted pictures, has
`images: [{"sha256","media_type","width","height","bytes"}]`, with `pages` for a whole PDF file (`application/pdf`), `from` for one that was made smaller (what it was, in words) and `refused` for one that
the provider would not take for its size, which is not sent again; the bytes are in
`images/<sha256>` in the session's state folder, never in the transcript or in
events.

`tool.start` carries `tool_call_id`, `tool`, `arguments` and `command` (the
call's command, path or agent id, bounded at 400 characters; clients clip it
to their width). For shell tools `tool.end` carries `summary` (the first
stdout line, `(No output)`, or `Error: Exit code N`), `output` (up to 12
further stdout lines), `stderr` (stderr lines, at least the first two) and
`more` (lines left out).

After a command that changed files `tool.end` can have `changes`, and so has the
transcript entry: `files` (at most five, each with `path` from the project folder,
`state` `created` or `deleted`, `added`, `removed`, `lines` of a patch from its first `@@`
on and, when some are left out, `cut`), `more` for how many other files changed, and
`shared` when another command ran in the project meanwhile. The model does not get it.

When a call names files that rules or instruction files of folders below are
for, `output` ends with a line `Loaded <path>` for each file that loaded with
it. Their text is in `project_instructions` of the tool result; the transcript
entry records their paths in `instructions`. Skills that such a call makes known are in
`project_skills` of the result; `output` then ends with `Skills: <names>` and `tool.end`
has `"skills": true`: a client reads `GET /v1/skills` again.

When a rule, a mode, a hook or the person did not let a call run, its
`tool.end` has `refused`: what the model was told. `refused_by_hook` is `true`
when a `PreToolUse` hook decided it. `refusal`, where there is one, says why in
parts, for a client that speaks another language: `by` is `rule` (with `rule`
and its `source`, a settings file, or `from`, which says in words where else it
stands, and `path` for a file that it keeps closed), `hook` (`reason`, `path` for one about a file), `auto_mode`
(`reason`, none for the fixed checks; `writes`, a list of `files` that the
command would write and `why` it may not: `outside`, `protected`,
`folder_unknown`, `mode`, or `name_unknown` without files),
`auto_mode_unchecked` (`reason`, and `approval`: why nobody allowed it),
`outside` (`path`, `setting`) or `plan_mode`. A refusal without it is said by
`refused` alone.

A call that runs an on-demand MCP tool through the `mcp` tool is reported as the
tool it runs: `tool` and `name` are `mcp__<server>__<tool>`, `arguments` the
inner arguments, and both events carry `"via": "mcp"`. The transcript keeps the
call to `mcp`.

Task metadata `allowed_tools` and `disallowed_tools` (one permission rule
per line) are added to the settings' allow and deny rules for that task. A
deny rule that names a whole tool (`WebSearch`, `Write`) removes the tool from
the run's tool list instead of refusing each call.
Subagents and turns started by a message inherit `disallowed_tools` and the
other restricting keys (`tools`, `bare`, `disable_skills`, `setting_sources`,
`mcp_config`, `strict_mcp_config`, `require_hooks`, `settings`, `restricted`), not
`allowed_tools`.

Task metadata `restricted` (`"true"`) is `--restricted`. From the first task that has it on, the session
does (`restricted` in `GET /v1/sessions/ID`), whatever later tasks say, and so do its copies. A server that
holds sessions to it has the capability `restricted`.

Task metadata `settings` is `--settings`: a JSON object with keys of
`settings.json` that count for this run, over the settings files and under the
managed ones. `env` and `hooks` in it are refused (422) when the request comes from a program that
the daemon started, or, on Linux, from one it cannot identify. Keys that all conversations share, and unknown ones, fail the task;
a shared server takes only `permissions`. A server that reads it has the
capability `settings`.

Task metadata `json_schema` (a JSON Schema object) gives the run a
`structured_output` tool with that schema as its parameters. A call that
passes a basic check (type, required, properties, items, enum) ends the run:
the output is the compact JSON and `task.completed` carries
`structured_output`. An answer that is text only, or does not pass, is sent back. The
fifth (`MAX_STRUCTURED_OUTPUT_RETRIES`) fails the task, with the `reason`
`structured_output_retry_exhausted`.

Task metadata `new_session_id: "true"` with a `session_id` that is a UUID
not in use creates the session under that id (`onlybash --session-id`); a
non-UUID is refused with 422 and an id in use with 409.

Task metadata `no_session_persistence: "true"` on a top-level task makes the
daemon delete the session record and its folder when the run ends, and stop
its shells. The task record, its events and subagents' sessions stay until
`DELETE /v1/sessions/{id}`, which print mode calls once it has the result. A
session that already had a task without this key is kept: it was there before
the run.

Task metadata `no_spending: "true"` keeps what the task, its subagents, and
`/compact` and goal checks of its session cost out of `GET /v1/spending`. The
CLI sends it with `--no-session-persistence`.

Task metadata `mcp_config` (a JSON object of name → server config) adds MCP
servers for the task, scope `dynamic`, replacing same-named ones;
`strict_mcp_config: "true"` drops every configured server first.

Task metadata `setting_sources` (comma-separated `user`, `project`,
`local`) limits which settings files supply the task's permission settings;
`bare: "true"` leaves out all three. Managed settings always apply.
The daemon reads project settings from the task's `settings_dir`, else its
`project_dir`, never from its own working directory. The server sets
`settings_dir` when it makes a worktree: the run works in the worktree under
the permission rules of the project it came from, whose untracked
`settings.local.json` is not in the worktree. Later turns there keep it.
A session whose agent went into a worktree has `worktree` (`path`, `dir`, `from`, `branch`, …):
a task that names the folder it came from works in the worktree, and has `worktree_from`.

Task metadata `session_start` (`resume`, `clear` or `fork`) says how the
conversation starts with this prompt, for `SessionStart` hooks; a session's first
prompt is a `startup` without it.

Task metadata `require_hooks: "true"` fails the run before its first model
call when a configured hook would not run: not approved, changed, denied,
switched off, invalid or unsupported, or on a server that runs none.
Subagents and later turns inherit it.

Task metadata `permission_prompt_tool` names an MCP tool that decides
permission prompts for the task (Claude Code's contract: input
`{"tool_name", "input"}`, answer `{"behavior": "allow"|"deny", "message"}`).

Task metadata `bare: "true"` runs the task in minimal mode: no skills, no
memory files or auto-memory, only `mcp_config` MCP servers, no settings
permission rules, and no web tools unless metadata `tools` names one.

Task metadata `disable_skills: "true"` removes the `skill` tool
(`--disable-slash-commands`).

Task metadata `piped_input: "true"` says that the input has text from standard
input in it: a skill's commands that take arguments are then left to the model,
unless the arguments are one plain word.

Task metadata `ultracode` = `"true"` has the model plan [workflows](workflows.md#ultracode) without being asked;
`workflow_keyword` = `"true"` says that the person asked for one in this prompt, and holds for this task only.

Task metadata `plan_beside` = `"true"` says that the client shows a plan while the conversation goes on: `enter_plan_mode`
and `exit_plan_mode` then work without turning plan mode on, and the permission mode stays as it is until the plan is answered.
`plan_asked` = `"true"` with it says that the person wants a plan for this prompt first, and holds for this task only.

Task metadata `thinking` = `off` asks for replies without thinking, where the model
and the provider's `reasoning.off` allow it; `on` asks for them with it. Without either
`alwaysThinkingEnabled` of the settings counts. A subagent has its parent's.
Task metadata `effort` (`low`…`max`, or one word of the provider's own) sets the reasoning effort of every
model call in the task. The `effort` of a skill goes before it from
where the skill is used to the end of the task, unless `effort_fixed` is `"true"`. The server does not read `effortLevel` or
`modelSettings`: the client that starts a conversation does, and sends the level.

Task metadata `tools` limits the built-in tools offered: `none`, or tool
names (Claude Code or OnlyBash names, comma or space separated). MCP tools,
`finish` and `structured_output` always stay.

Task metadata `add_dirs` (absolute folders, one per line) adds folders the
file tools may use for that task, like `permissions.additionalDirectories`;
the system prompt names them. On the per-user daemon their
[skills, commands and agents](skills-and-mcp.md#skills-of-added-folders) count too.

Task metadata `named_files` (absolute paths, one per line, at most 20) lists the
files a person named in this prompt; `view_image` may open them outside the
project in this task, if they are images and no rule, sandbox or link stands
against it. The TUI sends it. A client should send only what a person typed or
dropped, never a path from a file, a page or a program's output. Ignored by a
server without local projects and for tasks marked as a subagent's, a message's,
a wake's, a schedule's or a workflow's.

Task metadata `shell_output` is a JSON list of texts: commands that the person ran
since the last prompt, with their output. Each becomes a user entry of the
transcript before the prompt. Ignored for a task that no person started.

Task metadata `file_mentions` (one path per line, without the `@`, at most 100;
`a.txt#10-20` or `a.txt#10` for some lines, unless a file has that name)
lists the files a person mentioned with `@` in this prompt. The run adds each at
the end of the prompt's transcript entry, between `<mentioned-files>` and
`</mentioned-files>`: a line for each, an empty line, the contents. Limits and
rules are in [tui.md](tui.md#files-in-a-prompt). Outside the working folders a
file must be in `named_files` too. `file_mentions_off` = `true` only names the
files. Ignored where `named_files` is.

A user entry of the transcript has more in its `content` than a person typed when
the run added something for the model: the note of plan mode, a skill's
instructions, a hook's text, mentioned files, notices of background work. Such an
entry has `shown`, what a person sees of it: `text` (as typed; absent when nobody
typed it), `files` (a line for each mentioned file) and `notices` (rows above the
prompt, each with `text` and maybe `state`, `completed`, `failed` or `stopped`,
and `detail`). Go by it and not by the marks in `content`, which can stand in a
pasted text too. An entry without `shown` was typed as it is, or is of an older
version; that one may have `mention_bytes`, the length of the files at its end
(from `\n\n<mentioned-files>` on), and `command_bytes`, the length of the
`<command-name>` and `<command-args>` lines at its start; 0 says that it only
looks so.

Task metadata `pasted_images` (one name per line) lists pictures a person pasted
into this prompt. A name is 32 lower-case hex digits, of a file that the client
wrote to `~/.onlybash/pasted/` (mode 0600). The daemon sends the pictures with
the prompt, keeps them as `images` of the prompt's transcript entry, and deletes
the files. A picture that is missing or over the limits becomes
`[image no longer available]`. A client on another computer sends each picture
first: `PUT /v1/pictures/{name}` with its bytes as the body (at most 32 MB; 10 and
64 MB may wait for their prompt), and each file with `PUT /v1/files/{id}?name=`,
which answers with the `path` that the agent can read (capability `files`; the
name and the id are 32 lower-case hex digits, and the same one again replaces
what it named). Both routes refuse a program that an agent started (`403 only_the_person`), here and
through `/v1/remote/hosts/{host}/`. A picture waits an hour for its prompt, and then as long as
the prompt waits for its turn, at most a day. The server keeps 2000 files and 1 GB (`507 full`).
Ignored in a turn that an agent or another program started.

Task metadata `fallback_model` (comma separated) lists models the runtime
goes on with, in order, when the turn's model is not available: its server
failed or was overloaded until the retries ran out, or it does not exist. A
rate limit (429) changes no model. It goes before the setting `fallbackModel`. Each switch emits
`model.fallback` (`from`, `to`, `error`, `turn`; or `restricted: true` when the settings do not allow `from`); the task stays on the model
that answers, and the next one begins with its own model again. The first reply of the other
model carries the sentence for it as `notice` in the transcript. A
lost connection, a refused key, an invalid request and a prompt that is too
long do not switch.

Task metadata `system_prompt` replaces the run's built system prompt and
`append_system_prompt` is added to its end (`onlybash --system-prompt`,
`--append-system-prompt`).

Workflow phase tasks (goal-max, PRD-018) carry the read-only
labels `workflow_run_id` (`wfr_…`), `workflow_phase` (e.g. `implement_goal`)
and `workflow_attempt` (1-based) in their metadata, which clients may show.
They also carry `append_system_prompt` (the workflow's contract and phase
prompt) and `workflow_mode_ceiling` (the phase's mode ceiling, e.g. `plan`:
the run's mode is the more restrictive of the session's and this one, unless
the session's mode was changed during the active run).

A workflow run record (`core.WorkflowRun`, PRD-022) has `workflow_run_id`,
`workflow`, `session_id`, `state` (`running`, `paused`, `completed`,
`failed`, `cancelled`), `pause_reason` (`person`, `cancelled`, `gave_up`,
`rate_limited`, `provider_away`, `provider_refused`, `settings_unreadable`, `error`, `daemon_stopped`),
`pause_detail` (what the provider said), `resume_at` (when a run that waits for the
provider goes on by itself) and `waits` (how often it did so in a row), `intent`, `phase`,
`phase_iteration`, `attempt`, `phase_task_id`, `phase_task_iteration`,
`phase_task_ids`, `context` (the workflow's own state; for goal_flow, its
phase, goal list and attempt counts), `owner`, `lease_expiry`, `version`,
`created_at`, `updated_at` and `finished_at`. See *Workflow runs (`/goal-max`)* for the routes.

`task.completed` carries `ended_by_tool` when a workflow's turn-ending tool
(for example `verify_goal`) completed the run.

`task.completed` carries `output`, `tokens` and their split `input_tokens` /
`output_tokens`, `cost_usd`, `elapsed_ms` (the run's duration), and the turn
count (`turn` from the runtime, `turns` from the executor), plus
`structured_output` under `--json-schema`. A task records one `task.completed`,
written only after the task is stored as `COMPLETED`, so `GET
/v1/tasks/{id}/result` called on seeing it never answers 409 "task is not
finished". (Older daemons wrote the runtime's own completion event
first, while the task was still `RUNNING`, and a second one followed.) `onlybash -p --output-format
json|stream-json` builds Claude Code's result object from it.

`task.completed`, `task.failed` and `task.cancelled` also say `cache_read_tokens`,
`cache_write_tokens`, `api_ms` (how long the model's replies took, with the
waits before a retry; a request that got no reply is not in it) and `deferred_tool_use` (`id`, `name`, `input` of a call that a hook put off; else left out) and `stop_reason` (why its last reply ended, `""` without
one). `task.failed` has `reason`, one of Claude Code's `terminal_reason` words:
`max_turns`, `budget_exhausted`, `structured_output_retry_exhausted`, `prompt_too_long`, `hook_stopped`,
`api_error`, `turn_setup_failed`; it is absent when the run could not begin.
When the provider gave no answer, `failure` says why: `server_error`, `rate_limit`,
`connection_failed`, `authentication_failed`, `billing_error`, `model_not_found` or `invalid_request`.
When a rate limit stopped the turn and the provider said when that ends, `retry_at`
is the time (RFC 3339, UTC). For a turn that ended at a limit, `limit` says which: `kind` is `cost`
(dollars; `session` is true for the budget of the whole conversation), `tokens`, `time` (seconds) or
`turns`, `max` the limit and `used` what was used. When the last answer broke off and no retry brought it
whole, or the output limit or a content filter cut it short, `partial_output` is
the longest part that came; it is in the transcript too.

`task.started` has `from`: `project_dir`, `provider`, `model`, `parent_task_id` and
`workflow_run_id` as far as the task has them, so that a damaged list of conversations
can be [rebuilt](OPERATIONS.md#a-damaged-list-of-conversations) from their logs.

With the task metadata `describe` = `true`, which `onlybash -p` sets for JSON
output, `task.started` has `about`: `tools`, `mcp_servers`, `mcp_server_errors`,
`slash_commands`, `agents`, `plugins` and `plugin_errors`, as in the
[init line](reference.md#what-a-script-reads-from--p); and the last event has
`model_usage`, one row for each model the turn, its subagents and its goal
checks used (`name`, the token counts, `cost_usd`, which is `null` when no
reply had a known price, `unpriced_tokens`, `context_window` when it is known and `max_output_tokens`).

### Subagent lifecycle events

When a task delegates through the `task` tool, the **parent** task's stream
reports each child, so clients can show it without polling:

```text
subagent.started   {"child_task_id":"tsk_c","agent_id":"agt_c","agent_name":"researcher",
                    "description":"Survey the code","background":true,"depth":1}
subagent.progress  {"child_task_id":"tsk_c", …, "tool":"bash","command":"ls",
                    "tool_uses":3,"tokens":12800}
subagent.finished  {"child_task_id":"tsk_c","agent_id":"agt_c","agent_name":"researcher",
                    "description":"Survey the code","background":true,
                    "state":"COMPLETED","elapsed_ms":21034,"tool_uses":4,"tokens":34500,
                    "error":"…only on failure"}
```

Every subagent event also carries `tool_call_id`, the parent's `task` tool
call that spawned the child, so a client can update that call's row in
place. `subagent.progress` is recorded once per tool call the child makes
(`tool_uses` counts them; `tokens` is the child's usage so far, when known);
`subagent.finished` carries the final counts. A grandchild reports to its
own parent only.

`subagent.started` also carries the child's `model`, which the child task's metadata
has too, and, for an agent defined
in a file, `definition` (its name), `color` and `warnings` (a list); the last two are
absent when empty. The `task.completed` of an agent that reached its `maxTurns` has
`partial: true`.

In a git project each child works in its own worktree: `subagent.started`
then carries `worktree` (its path) and `worktree_branch`, and the child
task's metadata `worktree`, `worktree_branch` and `project_dir` (the
worktree folder). `task` accepts `isolation`: `"worktree"` (fail if one
cannot be made) or `"none"` (work in the parent's folder).
Every `task` call runs in the background: the tool returns
`{"status": "dispatched"}` at once and `background` is always true
(`"wait"` and `"run_in_background"` are still accepted and ignored).
Several `task` calls in one model message run in parallel. A run that nobody
wakes later does not end while its background agents work: a delegated child
(`parent_task_id` set), or a task submitted with
`metadata.await_background_agents = "true"` (`onlybash -p` sets it), waits
for the next agent, or command that went to the background at its timeout, to
finish, gets its answer as a notice and goes on, so
its result includes the agents' answers. A background child's answer is delivered to the parent as
a `<task-notification>` (before its next model call, or in a new turn the
TUI starts when the parent is idle). A
background child may finish after the parent task's stream has closed; its
`subagent.finished` is still recorded and visible through
`GET /v1/tasks/{task_id}/events`. The child task itself carries
`metadata.delegated="true"`, plus `metadata.description` and
`metadata.background="true"` when set.

## Example: full lifecycle over curl

```sh
# 1. Create an agent
AGT=$(curl -s -X POST localhost:8080/v1/agents -H 'Content-Type: application/json' -d '{
  "name":"research-agent","model":"claude-sonnet-5-5","runtime":"freehand",
  "execution":{"mode":"autonomous","max_runtime":600,"max_budget":1.0}}' | jq -r .id)

# 2. Submit a task (idempotent)
TASK=$(curl -s -X POST localhost:8080/v1/agents/$AGT/tasks \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: demo-1' \
  -d '{"input":"Summarise the README in three bullets"}' | jq -r .task_id)

# 3. Stream progress
curl -N localhost:8080/v1/tasks/$TASK/events/stream

# 4. Read the result
curl -s localhost:8080/v1/tasks/$TASK/result | jq -r .output
```

## Streaming format

`GET /v1/tasks/{task_id}/events/stream?after_seq=<n>` responds with
`Content-Type: text/event-stream`. `after_seq` (integer ≥ 0) resumes after that
sequence. Without it the `Last-Event-ID` request header is used (an
EventSource client sends it automatically on reconnect); when both are
present the query wins. The default 0 replays the whole retained log, and a
cursor past the newest event is valid: the stream waits for new ones.

```
retry: 1000

id: 12
data: {"event_id":"evt_...","task_id":"tsk_...","seq":12,"type":"tool.start","data":{"tool":"bash","command":"ls"},"at":"..."}

id: 13
data: {"event_id":"evt_...","task_id":"tsk_...","seq":13,"type":"task.completed","data":{"turns":3,"cost_usd":0.02},"at":"..."}
```

The stream opens with `retry: 1000` (a 1 s reconnect delay), and every frame
carries its sequence as `id:`, so a standard SSE client can resume with
`Last-Event-ID`. When the cursor is below the retained window (stream frames
are kept as a bounded tail per task), the stream first sends one synthetic
`events.gap` event carrying `data.requested_after` and `data.oldest_seq`. It
has no `event_id` of its own and is never stored:

```
id: 500
data: {"task_id":"tsk_...","seq":500,"type":"events.gap","data":{"requested_after":12,"oldest_seq":500},"at":"..."}
```

The stream closes after a terminal event (`task.completed`, `task.failed`,
`task.cancelled`) or when the client disconnects. When a task is over and its log
has no such event, because the server was killed in between, the stream says it
from the task's state, with `"from_state": true` in `data`; that event is not in the
log. While the server still has events of the task to store, it waits for them,
up to 30 s. Events are pushed as they
are appended (no polling interval); keep-alive `: ping` comments are written
every 15 s while idle. The `onlybash` client reconnects from the last event it
saw with a capped backoff, so a dropped connection does not end a turn whose
task is still running.

## Change notifications (`GET /v1/events/stream`)

A long-lived SSE stream of lightweight change notices, so clients refresh
only what a change touched instead of polling list endpoints. Optional
filters `?session_id=` and `?agent_id=` narrow the subscription;
`session_id` may list several ids separated by commas (`?session_id=a,b`),
which is how a remote host's follower watches every mirrored session in one
stream.

```
data: {"type":"task.changed","task_id":"tsk_...","session_id":"ses_...","agent_id":"agt_...","state":"RUNNING","seq":12,"at":"2026-12-16T12:00:00Z"}

data: {"type":"session.changed","session_id":"ses_...","agent_id":"agt_...","at":"..."}
```

`"state":"rewound"` in a `session.changed` says that the conversation lost its last messages
(`POST /v1/sessions/{id}/rewind`) or got back what a summary had replaced: read its transcript again. `by` is the
[terminal](#change-notifications-get-v1eventsstream) that did it, absent for another client.

The per-user daemon also sends `{"type":"daemon.handover","state":"exiting"}`
just before a handover exits (reconnect: the next connect starts the installed version) (PRD-052). Up to v0.8.207 there is also `"state":"abandoned"`: tasks still ran after 30 minutes.

A schedule that was added, removed, claimed a slot or finished a run sends
`{"type":"schedule.changed","schedule_id":"sch_...","state":"active"}`
(`deleted` once it is removed).

A terminal that names itself and the session it shows
(`?terminal=<any id>&viewing=<session_id>`) is told how many **other**
terminals show that session, at once and whenever it changes (`others` is
absent for none):

```
data: {"type":"session.viewers","session_id":"ses_...","others":1,"at":"..."}
```

A terminal counts while its stream is open. Its other requests carry the same
id in the header `X-OnlyBash-Terminal`; one that made none for 75 s (a
connection that died unnoticed) stops counting within 15 s more, until it is
heard of again. The count is per server process: several servers on one
PostgreSQL store do not know each other's terminals.

Notices are hints: clients still fetch the task/session/subagent state they
need. The first goes out at once; those that follow within 50 ms arrive
together, and of several that differ only in `seq` and `at` only the newest is
sent. Slow consumers may miss a notice and should keep a slow
reconciliation poll. Servers without this endpoint return `404`; older
clients keep polling.

## Messages between agents (`send_message`)

The `send_message {to, message}` tool reaches a run's subagents, its parent
(for a subagent), and other top-level sessions in the same daemon (the 30
most recently updated). Without `to` it returns `recipients[]` of
`{name, kind: subagent|parent|session, session_id, state: busy|idle}`.
`to` is matched first as an exact session id, then as a name or alias,
then as a unique name prefix, so a session id always reaches that session.
A name that several subagents have is refused, with the session id and state of each.
The `task` tool refuses a session, task, approval or message id as
`agent_id` (an unknown name spawns a new subagent with that name).

Delivery: a **busy** recipient (a non-terminal task in its session) gets the
message queued as a notice, read as a `<task-notification>` before its next
model call; the result's `status` is `queued`. If that turn makes no more
model calls, the message starts a turn as soon as it ends; after a cancelled
turn it waits for the next one. An **idle** recipient gets a
new task in its session whose input is the framed message and whose
metadata carries `message_from` (the sender's session id) plus the
recipient's last `project_dir` / worktree; `status` is `started` and
`task_id` names it. Of two messages at the same moment one starts the turn and the
other is queued for it. A message that finds another turn just beginning looks
again for about half a second: it is queued for that turn, in whose mode the rule below is
applied, or starts its own. `onlybash msg` does the same. When the agent that started a subagent writes to it after its
end, the answer comes back to that agent as a notice. The TUI polls its own session every 2 s for such tasks
(`GET /v1/tasks?session_id=…`) and streams them as turns.

A turn that a message starts in another top-level session is never in a looser
permission mode than the sender's; the result's `permission_mode` names the
narrower mode, and the session's own mode stays. A busy session in a looser mode
refuses the message. The session that started the sender with `spawn_session` always gets it.

The framed message reads `Message from <sender> (session <id>). If it asks
for an answer, reply with send_message to="<id>".` followed by the text.
A session on a **remote host** (a mirror, `kind: "remote"`, named
`<host>:<title>`, alias `<host>:<remote id>`) is reached through that host's
API: a message to a busy session is posted to it (`queued`); an idle one gets
a new task there with metadata `message_from=<machine>:<session>`
(`started`, `task_id` is `<host>:<task id>`). The framed text says the
answer comes back by itself, and it does: the follower gives the finished
turn to the session that sent the message, not to the one that started the
remote session. The answer of a turn a message **joined** goes to the session
whose turn it was and to the one that wrote. A host's data never chooses the
reader: only sessions this daemon recorded as having written (the mirror's
`remote.askers`) or as the spawner can be one. A `<host>` with the capability
`messages.back` is also told the sender's address `<machine>:<session>`: its
session can write there with `send_message` at any time, as it can to its
spawner. The message is kept as the event `session.message` (`to`,
`message`; at most 8 KiB) of the running turn, `status` is `sent`, and the
origin fetches it, also after a dropped connection. It arrives as a notice
that says it comes from an agent elsewhere, not from the user, and that it
gives no permission. Of the turns and messages of one session on another
machine, ten come through one by one, one more each minute, and one more for
each message that goes to it. After that they are put together: one notice with
their number and the newest three in full, first after a minute, then after 2,
4, 8 and 10 while they go on. Its `session.notice_delivered` has the `kind`
`several`, the number as `outcome` ("57 turns and 1 message") and the state of
the last turn as `last_outcome`. A message whose answer is lost on the way is sent again
under the same id for up to 90 seconds and counts once, also when it joins a
running turn or the host's daemon starts again meanwhile (capability `messages.once`; an older host gets it once, and the
error says that it may have arrived). `onlybash msg <host>:<session>` does the
same. The sender's API token and keys never go to the
host; only the host's own token does.

## Spawned sessions (`spawn_session`, `session_status`)

A run on the per-user daemon (which works in the user's folders) can start
another **top-level** session in the same daemon, as `onlybash --bg` does:

`spawn_session {prompt, name?, project_dir?, model?, effort?,
permission_mode?, isolation?: none|worktree, host?, notify? = true}`

* `project_dir` is absolute, `~/…`, or relative to the spawner's project; it
  must be an existing directory (folders are never created). It defaults to
  the spawner's project.
* The new session gets its **own agent** (`onlybash-cli`) on the daemon's
  default provider and model; `model` may be `model` or `provider/model`.
  No approval and no budget is copied from the spawner, but its restrictions are
  (`disallowed_tools`, `tools`, `settings` …). `permission_mode` sets the first
  turn's `execution.permission_mode`, at most as loose as the spawner's mode at
  that moment ([more](configuration.md#sessions-that-the-agent-starts)); the result has the one in force.
  `effort` goes in the task metadata.
* `isolation: worktree` adds a git worktree of `project_dir` and runs there
  (metadata `worktree`, `worktree_branch`, `settings_dir`).
* The task has **no `parent_task_id`**: the spawned session is its own
  conversation (its model requests carry its own session id). Lineage is
  the session's `spawned_by {session_id, task_id, tool_call_id, at,
  notify}` and task metadata `spawned_by_session`, `spawned_by_task`,
  `spawned_by_tool_call`; interactive=`true`, `project_dir` set.
* The call is idempotent per tool call: a retry of the same `tool_call_id`
  returns the same session with `existing: true`.
* Result: `{session_id, task_id, name, host: "local", project_dir, status:
  "started", attach: "onlybash attach <name|id>", worktree?, existing?,
  permission_mode?, message?}`; `message` says that the mode is a narrower one than asked for.
* `host` names a remote host (see [Remote hosts](#remote-hosts)); then
  `workspace` says what the session works on there:
  `{dir}` (a folder on the host; default its `project_dir` or the host's
  `defaultProjectDir`), or `{git: {url, ref?}}` (the host clones it), or
  `{git: {from_local: true, include_uncommitted?}}` (this daemon sends the
  spawner project's `HEAD`, plus staged and unstaged changes when asked, as
  a git bundle, at most 200 MiB). `workspace` without `host` is refused.
  Ids in the result are `<host>:<id>`, `attach` is `onlybash attach
  <host>:<name>`. Refusals carry the reason: an unknown host (the names are
  listed), `allowSpawn` off, `maxSessions` reached, the host unreachable,
  unauthorized or incompatible, or the host's own refusal (`host "box"
  refused the session: …`).
* The spawner's task records `session.spawned` (`session_id`, `task_id`,
  `name`, `host`, `project_dir`, `tool_call_id`).

When a spawned session's top-level turn ends (completed, failed or
cancelled) and `notify` is true, the spawner is told: `Session "<name>"
(<id>) finished its turn: <state>.` plus the answer (at most 8 KiB) or the
error, marked as a status update that needs no reply, and how to continue
it (`send_message`), follow it or stop it (`session_status`) if wanted (a
notice that asked for a reply made models message the session, which ended
another turn and sent another notice). A working spawner reads it before its
next model call. For an idle one the daemon starts a turn (settings
`notifySpawner: "wake"`, the default), as for background work that ends, with
the task metadata `wake: "session"` and within the settings `backgroundWake`
and `backgroundWakeLimit`. `"queue"` prepends it to the next turn instead, and
`"turn"` starts a turn whose prompt is the notice, without that limit. The
spawner's running task (else the task that spawned it) records
`session.notice_delivered` (`session_id`, `name`, `task_id`, `outcome`,
`delivery`: `queued|turn`, `summary`; `held: true` when the spawner is idle
and no turn starts for the notice; `kind: "message"` and no `outcome` for a
message from a session on another machine; `kind: "hook"`, with the hook's event as
`name`, for an `asyncRewake` hook that found a problem). The change stream says so with
`session.notice` (`session_id`, `task_id`, `seq` of that event), so a terminal
shows it when no turn runs. Queued notices live in the daemon's
memory: a restart before the spawner reads them loses them.

`session_status {session_id?, action?: status|output|stop|list|hosts, limit?}`
reaches only sessions spawned from the same conversation (any session of
it, so subagents share the family); `session_id` is an id, a name, or a
unique name prefix. `status` returns `{session_id, name, host, project_dir,
status: running|idle|stopped|failed, current_task, last_task_state, turns,
tokens, cost_usd, started_at, updated_at, spawned_by}` from the store, with
no model call. `output` adds the last `limit` (default 20, at most 200)
transcript entries, each cut to 2000 bytes, and `last_result` /
`last_error`. `stop` cancels the session's running turns and its background commands, also
when no turn runs; `stopped_commands` says how many commands (the session stays;
`DELETE /v1/sessions/{id}` deletes it). `list` returns `sessions[]` and `count`.
`hosts` returns the remote hosts with `{name, description, status,
allow_spawn, max_sessions, running}` (no URL, no token). A session on a
host is named `<host>:<name|id>`; `status`, `output` and `stop` read and
act on the host.

### Remote hosts

A daemon may start and follow sessions on **other OnlyBash servers**
(PRD-011, PRD-012, PRD-015). Hosts are defined in the user's settings
`remoteHosts` ([configuration](configuration.md#remote-hosts)); project
settings cannot add one.

* `GET /v1/runtime/info` reports `api_version` (1), `machine_id` and
  `capabilities` (`sessions`, `spawn`, `events.stream`, `messages`,
  `notices`, `bundles`, `messages.back`, `messages.once`, `messages.turn`, `settings`, `files`). A host is usable when `api_version` is 1 and it
  has `sessions` and `events.stream`.
* `GET /v1/remote/hosts` → `{hosts: [{name, url, ssh?, description,
  status: ready|unreachable|unauthorized|incompatible|misconfigured,
  reason?, version?, machine_id?, api_version?, allow_spawn, max_sessions,
  sessions, token_source}]}`. Tokens are never listed (`token_source` says
  where one comes from: `token`, `tokenEnv`, `tokenHelper`, `auth.json`,
  or `ssh` for a host reached over SSH, whose remote daemon's control key
  is read over the SSH channel and kept in memory; PRD-013). With
  `?check=false` only the names, without asking the hosts. An SSH host's
  requests go through its tunnel (`~/.onlybash/ssh/<name>.sock`); the
  proxy, spawn, mirrors and notices work the same.
* `ANY /v1/remote/hosts/{host}/{path…}` is a **reverse proxy** to the host:
  `/v1/remote/hosts/box/v1/sessions/ses_1` is the host's
  `/v1/sessions/ses_1`. The caller authenticates to this daemon; the proxy
  replaces `Authorization` with the host's token and drops cookies; SSE
  streams pass through unbuffered. A redirect that the host answers is not
  followed and not passed on (`502 remote_host`): it could turn a request for
  the host into one to this computer. Requests share a few connections, which
  end with the tunnel or when the host is changed or removed in the settings.
  `onlybash attach|logs|stop <host>:<name>`
  and approvals answered from here use it.
* `POST /v1/remote/spawn` (on the host, `Idempotency-Key` header) takes
  `{prompt, name?, model?, effort?, permission_mode?, workspace?, notify?,
  origin: {machine, session_id, task_id, tool_call_id}}` and answers `201`
  with the spawn result. For [a program of an agent](configuration.md#programs-of-the-agent) the
  origin is the conversation that it works for, whatever it names. The host records `spawned_by.host` = the origin's
  machine and never notifies over the network (the origin follows it). A
  retry of the same origin tool call returns the same session. Refused
  (`403 remote_spawn_refused`) when settings `acceptRemoteSpawn` is `false`
  or `ONLYBASH_REFUSE_REMOTE_SPAWN` is set.
* `POST /v1/remote/bundles` (on the host) stores a git bundle (at most
  200 MiB, checked with `git bundle list-heads`) and returns `{bundle_id}`
  for `workspace.git.bundle_id`.

**Mirrors.** The origin keeps a local session record for each remote
session: id `<host>:<remote id>`, `spawned_by` the local spawner, and
`remote {host, session_id, status: running|idle|needs_input|stopped|failed|
unreachable, last_task_id, last_task_state, last_brief, last_started,
last_finished, project_dir,
reason?, notified[], updated_at}`. One follower per host keeps them current
from the host's change stream (with a 30 s reconcile, and backoff to 30 s
while the host is down, when the mirrors read `unreachable`). Each finished
top-level turn on the host becomes one notice for the session that asked (the
spawner, or who sent the message that started the turn): its answer is read
first, then its task id is added to `notified`, then the notice is sent, so a
dropped connection neither loses nor repeats one. `GET /v1/sessions` lists mirrors with the
rest; `DELETE /v1/sessions/<host>:<id>` forgets the mirror (the session
keeps running on the host) and `?on_host=true` deletes it there first.

The tools are offered only by the per-user daemon, when settings
`spawnSessions` is not `false` and `ONLYBASH_DISABLE_SPAWN_SESSIONS` is
unset; a shared server never offers them.

Each session also has a **control socket** (`uds:<path>`): `GET
/v1/sessions/{id}` on the per-user daemon reports it as `control_socket`
(opening it if needed), or `control_socket_error` when it cannot be opened
(the TUI's `/status` shows either). It is also listed in
`recipients[]` as `socket`. `to` may be such an address: a session
of another daemon on this machine, or a `reply_to` a message gave. The
message then goes over the socket with this session's own socket as
`reply_to`. A message that arrives through a socket starts or joins a turn
in the same way, with `message_from` set to the sender's address, and is
framed as `<cross-session-message from=… from-name=…>`. The TUI shows such
turns when it is notified of the change, and also those that ended between
two checks. Protocol and CLI (`onlybash msg`, `onlybash sockets`):
[control-socket.md](control-socket.md).

import { INSTALL_URL, REPO_URL, LICENSE_NAME } from "./site";

export const DOCS_MARKDOWN = `# OnlyBash documentation

A working reference for the CLI, the HTTP surface and the AMP wire format. The
full specs live in \`docs/\` in the repository.

## Quick start

\`\`\`sh
curl -fsSL ${INSTALL_URL} | sh
onlybash auth login chatgpt   # or: export ANTHROPIC_API_KEY=sk-ant-...
onlybash
\`\`\`

Bare \`onlybash\` starts a per-user daemon on demand, so every window shares
sessions and agents.

\`\`\`sh
onlybash agent create --name research-agent --mode autonomous
onlybash task submit --agent research-agent "Explain the CAP theorem"
onlybash task watch tsk_...
onlybash run "Summarise README.md in three bullets"
\`\`\`

## CLI reference

| Command | What it does |
| --- | --- |
| \`server\` | Run the Agent API server |
| \`run\` | Run a single task and print the result |
| \`chat\` | Interactive terminal client |
| \`agent\` | Manage agents (create, list, get, delete) |
| \`task\` | Manage tasks (submit, get, list, watch, cancel, result) |
| \`session\` | Manage sessions (create, list, get, close, transcript) |
| \`auth\` | Sign in (ChatGPT OAuth) and manage API keys |
| \`config\` | Show or change settings and list providers |
| \`mcp\` | Add, list and approve MCP servers |
| \`skills\` | List the skills agents can use (SKILL.md) |
| \`status\` | Show the per-user daemon (pid, version, uptime) |
| \`update\` | Install the latest release (\`--check\` to only look) |

## Terminal

The TUI is captured frame by frame in \`evidence/*.ansi\` and replayed with xterm.js at /docs#terminal. Captured interactions:

- **Subagents**: Two subagents run in parallel with per-agent rows in the footer.
- **Ask**: ask_user_question opens a form, collects answers and returns them to the model.
- **Permissions**: A sensitive command pauses for approval: allow once, session, or decline.
- **Plan**: exit_plan_mode shows the plan and choices before edits run.
- **Models**: /model lists providers and discovered models, ready or not configured.
- **Skills**: /skills lists the SKILL.md files an agent can load.
- **MCP**: /mcp lists configured MCP servers and how to add one.
- **Web**: web_search returns ranked results; web_fetch reads a page and the model answers from it.
- **Background**: ctrl+b twice moves a running shell to the background; its panel shows status and output.
- **Messages**: send_message reaches another session, and its reply arrives as a message from that agent.
- **Status**: /status summarises the session; /usage shows the context window, cost and durations.
- **Hub**: the agents hub opens a background session awaiting input, replies, and returns to the new-session prompt.

## Tools

The agent edits files with bash. \`read\`, \`write\` and \`edit\` exist but are off by default.

| Tool | What it does |
| --- | --- |
| bash | Run a shell command now, or background it. |
| shell_output / kill_shell | Read or stop a backgrounded command. |
| transcript | Edit the model's own working memory. |
| task | Delegate to a narrower child agent (subagent). |
| send_message | Deliver a message to another session. |
| ask_user_question | Pause and ask a human instead of guessing. |
| exit_plan_mode | Leave planning and start executing. |
| web_fetch / web_search | Fetch a URL, or search the web. |
| skill | Load a SKILL.md the project provides. |
| finish | In guided mode, end the run with an answer. |

## Flags

| Flag | What it does |
| --- | --- |
| --bg [-n name] | Launch a background session |
| -p | Print the response and exit |
| --continue | Continue the latest conversation here |
| --resume [id] | Pick or resume a conversation |
| --settings FILE\|JSON | Model, provider and permissions for one conversation |
| --setting-sources | Limit which settings files supply permissions |
| --bare | Minimal mode |
| --debug[=FILTER] | Log API calls and events (--debug-file PATH) |
| -w, --worktree [name] | Start in its own git worktree |
| --permission-prompt-tool | Let an MCP tool answer permission prompts |
| --tools LIST | Offer only the named built-in tools |
| --disallowedTools | Take named tools away |

## Slash commands

/help, /model, /effort, /theme, /statusline, /keybindings, /compact,
/autocompact, /context, /usage, /cost, /memory, /permissions, /btw, /recap,
/rewind, /undo, /resume, /branch, /fork, /diff, /init, /add-dir, /copy,
/export, /rename, /background, /bg, /mcp, /skills, /goal.

In the TUI, \`/\` opens the command menu and \`! command\` on an empty prompt runs
a shell line and feeds the output back to the model.

## Environment

Environment variables override every settings file. Settings layer as user,
project and managed files, like Claude Code.

| Variable | Meaning |
| --- | --- |
| \`ONLYBASH_PROVIDER\` | Default provider |
| \`ONLYBASH_MODEL\` | Default model |
| \`ONLYBASH_API_KEY\` | API key for the default provider |
| \`ONLYBASH_BASE_URL\` | Override the provider baseUrl |
| \`ONLYBASH_SERVER\` | API base URL for the CLI |
| \`ONLYBASH_API_ADDR\` | Address the server listens on |
| \`ONLYBASH_DB_URL\` | PostgreSQL connection string |
| \`ONLYBASH_TRANSPORT\` | \`memory\` · \`nats\` |
| \`ONLYBASH_EXECUTOR\` | \`local\` · \`docker\` |
| \`ONLYBASH_API_TOKEN\` | Bearer token required on \`/v1\` |

## HTTP API

Base path \`/v1\`. All bodies are JSON. When \`ONLYBASH_API_TOKEN\` is set, every
request sends \`Authorization: Bearer <token>\`. \`GET /healthz\` is always
unauthenticated.

| Method | Path | Description |
| --- | --- | --- |
| POST | \`/v1/agents\` | Create an agent |
| GET | \`/v1/agents\` | List agents (\`?name=\`, \`?label=k=v\`) |
| GET | \`/v1/agents/{id}\` | Fetch an agent |
| PATCH | \`/v1/agents/{id}\` | Update fields (optimistic) |
| DELETE | \`/v1/agents/{id}\` | Delete an agent |
| GET | \`/v1/models\` | Every provider and its models |
| POST | \`/v1/tasks\` | Submit a task |
| GET | \`/v1/tasks/{id}\` | Fetch a task |
| GET | \`/v1/tasks/{id}/events\` | SSE event stream |
| POST | \`/v1/agents/{id}/sessions\` | Start a session |
| GET | \`/v1/sessions/{id}\` | Session detail + meter |
| GET | \`/healthz\` | Liveness (unauthenticated) |

\`\`\`http
POST /v1/agents
{
  "name": "research-agent",
  "description": "Autonomous research agent",
  "model": "claude-sonnet-5-5",
  "provider": "anthropic",
  "runtime": "freehand",
  "capabilities": ["bash", "web_search"],
  "execution": { "mode": "autonomous", "max_runtime": 3600, "max_budget": 5.0 }
}
\`\`\`

Errors:

\`\`\`json
{
  "error": {
    "code": "not_found",
    "message": "agent not found",
    "request_id": "..."
  }
}
\`\`\`

## AMP protocol

One transport-independent envelope for the session fabric. Delivery is at least
once; consumers claim an idempotency key before applying side effects.

\`\`\`json
{
  "protocol_version": "1.0",
  "message_id": "msg_01J...",
  "correlation_id": "tsk_01J...",
  "idempotency_key": "task.submit:tsk_01J",
  "source":      { "agent_id": "research-agent", "session_id": "ses_01J" },
  "destination": { "agent_id": "coding-agent",   "session_id": "ses_02K" },
  "message_type": "task.delegation.request",
  "payload": { "task": "Analyze the collected research data" },
  "delivery": { "mode": "durable", "priority": "normal" },
  "hops": 0
}
\`\`\`

## Configuration

Providers are data. Each entry names an \`api\`, a \`baseUrl\` and its key — add or
override them in \`settings.json\`.

\`\`\`json
{
  "provider": "gw",
  "model": "gpt-6-luna",
  "providers": {
    "gw": {
      "api": "openai",
      "baseUrl": "http://localhost:4000/v1",
      "apiKeyEnv": "GW_KEY",
      "discoverModels": true
    }
  }
}
\`\`\`

---

${LICENSE_NAME} licensed · ${REPO_URL}
`;

import { INSTALL_URL, REPO_URL, LICENSE_NAME } from "./site";
import { providers } from "./providers";

export const HOME_MARKDOWN = `# OnlyBash — Autonomous agent infrastructure in Go

An Agent API over a model-first runtime, wired together by a distributed session
fabric.

> Standardise how agents communicate, but do not standardise how they think or
> execute.

## Tools

The runtime exposes a short, fixed tool set (plus MCP tools when configured):

| Tool | What it does |
| --- | --- |
| \`bash\` | Run a shell command now, or background it. |
| \`shell_output\` / \`kill_shell\` | Read or stop a backgrounded command. |
| \`read\` / \`write\` / \`edit\` | Read, create or change files in the workspace. |
| \`transcript\` | Edit the model's own working memory. |
| \`task\` | Delegate to a narrower child agent (subagent). |
| \`send_message\` | Deliver a message to another session. |
| \`ask_user_question\` | Pause and ask a human instead of guessing. |
| \`exit_plan_mode\` | Leave planning and start executing. |
| \`web_fetch\` / \`web_search\` | Fetch a URL, or search the web. |
| \`skill\` | Load a SKILL.md the project provides. |
| \`finish\` | In guided mode, end the run with an answer. |

## Philosophy

The runtime is deliberately minimal. Autonomy is bounded by infrastructure —
CPU, workspace, network, budget and approvals — so the model owns strategy while
the platform owns the guardrails.

- **Harness as environment.** Capabilities and feedback, not prescribed steps. A
  short system prompt, a general-purpose Bash tool and an editable transcript.
  The model chooses its strategy.
- **Limits live in infrastructure.** Token, cost, runtime and turn budgets are
  enforced by the meter and the executor — never by asking the prompt to behave.
- **Memory is not state.** \`transcript.json\` is model-editable working memory.
  Task state, permissions and checkpoints live in the store and survive any
  summarisation.
- **Delegation only narrows.** A child session gets its own task, workspace and
  halved budget. It never inherits the parent's transcript, credentials or
  permissions.

### Autonomy modes

| Mode | What changes |
| --- | --- |
| \`guided\` | More explicit system guidance, smaller default timeouts, approval on sensitive commands. |
| \`adaptive\` | Model chooses tools and workflow within limits. |
| \`autonomous\` | Full control of execution order, context pruning and delegation. |

## Architecture

The API is management and communication. The runtime is autonomous execution.
Infrastructure owns security and durability. The model owns strategy.

\`\`\`
┌──────────────────────────────────────────────────────────────┐
│  Agent API (chi)   /v1/agents /v1/tasks /v1/sessions ...      │
├──────────────────────────────────────────────────────────────┤
│  Agent runtime     model loop · Bash tool · transcript file   │
├──────────────────────────────────────────────────────────────┤
│  Session Fabric    AMP envelope · registry · transports       │
├──────────────────────────────────────────────────────────────┤
│  Infrastructure    sandboxed exec · store · artifacts         │
└──────────────────────────────────────────────────────────────┘
\`\`\`

Packages: \`internal/core\`, \`internal/model\`, \`internal/runtime\`,
\`internal/sandbox\`, \`internal/fabric\`, \`internal/api\`, \`internal/tui\`,
\`internal/daemon\`.

Key invariants:

- **Agent ≠ session.** Identity is logical; a session is one execution instance
  on one machine.
- **Routing is location transparent.** A goroutine, a container or another
  cluster.
- **At-least-once, not exactly-once.** Idempotency keys and compare-and-swap
  state.
- **Artifacts by reference.** Storage holds payloads; the fabric carries URIs
  and checksums.
- **Task state machine.** \`TransitionTo\` is the single source of truth for
  legal edges.
- **Recovery is checkpoint + replay**, not magic.

## Agent API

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

An agent definition states identity and boundaries only — never a workflow.

\`\`\`
CREATED ─▶ ACCEPTED ─▶ RUNNING ─┬─▶ WAITING_FOR_APPROVAL ─┐
                                ├─▶ WAITING_FOR_AGENT ────┤
                                ├─▶ RECOVERING ───────────┤
                                └─▶ COMPLETED | FAILED | CANCELLED
\`\`\`

## Providers

${providers.length} built-in providers, each a data entry in \`settings.json\`:

Anthropic, OpenAI, ChatGPT subscription, OpenCode Zen, Command Code, Google
Gemini, xAI, Mistral, DeepSeek, Groq, OpenRouter, Together AI, Fireworks AI,
Cerebras, Moonshot AI, Azure OpenAI, Ollama, LM Studio, vLLM, llama.cpp server
and any OpenAI-compatible endpoint.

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

## Install

\`\`\`sh
curl -fsSL ${INSTALL_URL} | sh
onlybash auth login chatgpt      # or: export ANTHROPIC_API_KEY=sk-ant-...
onlybash                          # the TUI
onlybash -p "list the Go files"   # print one answer and exit
onlybash --bg "run the tests"     # background session
onlybash --continue               # pick up the last conversation here
\`\`\`

The installer downloads the latest release, verifies it against
\`checksums.txt\`, and installs to \`~/.local/bin\`.

Core commands: \`server\`, \`run\`, \`chat\`, \`agents\`, \`attach\`, \`agent\`,
\`task\`, \`session\`, \`auth\`, \`config\`, \`mcp\`, \`skills\`, \`status\`,
\`doctor\`, \`rm\`, \`restart\`, \`stop\`, \`kill\`, \`logs\`, \`update\`.

In the TUI: \`/model\`, \`/effort\`, \`/theme\`, \`/statusline\`, \`/keybindings\`,
\`/compact\`, \`/autocompact\`, \`/context\`, \`/usage\`, \`/memory\`,
\`/permissions\`, \`/btw\`, \`/recap\`, \`/rewind\`, \`/resume\`, \`/branch\`,
\`/diff\`, \`/init\`, \`/add-dir\`, \`/copy\`, \`/export\`, \`/rename\`,
\`/background\`, \`/mcp\`, \`/skills\`, \`/goal\`.\`

---

${LICENSE_NAME} licensed · ${REPO_URL}
`;

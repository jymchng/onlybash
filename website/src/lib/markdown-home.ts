import { INSTALL_URL, REPO_GO_MODULE, REPO_URL, LICENSE_NAME } from "./site";
import { providers } from "./providers";

export const HOME_MARKDOWN = `# OnlyBash — Open-source coding agent for your terminal

Free and open source under ${LICENSE_NAME}.

OnlyBash gives a model a shell, a sandbox and a budget. One Go binary, a 7 MB
download, with ${providers.length} providers or a model on your own machine.

## One line installs OnlyBash

Linux, macOS and Windows, on amd64 and arm64.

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

From source, with Go 1.26 or later:

\`\`\`sh
go install ${REPO_GO_MODULE}/cmd/onlybash@latest
\`\`\`

On Windows, download the .zip from ${REPO_URL}/releases. Stay current with
\`onlybash update\`.

## The full tool list

Five are always on. The bash tool does most of the work; the rest switch on with
a flag or a setting, and risky shell commands wait for your approval.

| Tool | When it is on |
| --- | --- |
| \`bash\`, \`shell_output\`, \`kill_shell\`, \`transcript\`, \`todo_write\` | Always |
| \`task\` | Delegation |
| \`send_message\` | Fabric |
| \`ask_user_question\`, \`exit_plan_mode\` | Interactive |
| \`web_search\`, \`web_fetch\` | Web tools |
| \`skill\` | Skills present |
| \`auto_memory\` | Auto-memory |
| \`structured_output\` | \`--json-schema\` |
| \`finish\` | Guided mode |
| \`read\`, \`write\`, \`edit\` | Off by default |
| \`mcp__<server>__<tool>\` | MCP servers |

> OnlyBash gives a model a shell, a short tool set, a sandbox, a budget and a
> transcript it can edit. It never hands the model a workflow.

## One daemon, every client

The terminal UI is one client of a local daemon. Your scripts use the same HTTP
API, follow its event stream, or run one task with \`onlybash -p\`. Sessions on
other machines join over NATS, and MCP servers add their tools.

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

## Works with ${providers.length} providers

Or a model on your laptop. ${providers.length} built-in providers, each a data entry in \`settings.json\`:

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

---

${LICENSE_NAME} licensed · ${REPO_URL}
`;

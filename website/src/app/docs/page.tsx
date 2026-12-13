import type { Metadata } from "next";
import Link from "next/link";
import { CodeBlock } from "@/components/code-block";
import { SectionHeading } from "@/components/section-heading";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";

export const metadata: Metadata = {
  alternates: { canonical: "/docs" },
  title: "Documentation — CLI, API and configuration",
  description: "Quick start, the CLI and its flags, slash commands, environment variables, the HTTP Agent API, the AMP protocol and provider configuration for OnlyBash.",
};

const cli = [
  ["onlybash [prompt]", "Open the TUI (runs a local server if none is reachable)"],
  ["onlybash --bg [-n name]", "Launch a background session"],
  ["onlybash -p [prompt]", "Print the response and exit (accepts piped input)"],
  ["onlybash --continue", "Continue the latest conversation in this directory"],
  ["onlybash --resume [id]", "Pick a conversation or resume its ID"],
  ["server", "Run the Agent API server"],
  ["run", "Run a single task and print the result"],
  ["chat", "Interactive terminal client"],
  ["agents", "Open the agent hub, or list sessions with --json"],
  ["attach ID|NAME", "Open a session by ID or part of its display name"],
  ["agent", "Manage agents (create, list, get, delete)"],
  ["task", "Manage tasks (submit, get, list, watch, cancel, result)"],
  ["session", "Manage sessions (create, list, get, close, transcript)"],
  ["auth", "Sign in (ChatGPT OAuth) and manage API keys"],
  ["config", "Show or change settings and list providers"],
  ["mcp", "Add, list and approve MCP servers"],
  ["skills", "List the skills agents can use (SKILL.md)"],
  ["status", "Show the per-user daemon (pid, version, uptime)"],
  ["doctor", "Check settings, daemon, provider and its API"],
  ["rm ID|NAME", "Take a finished background session off the list"],
  ["restart", "Restart the daemon"],
  ["stop [ID]", "Stop a session, or the daemon with no arguments"],
  ["kill ID", "Stop a session and keep its conversation"],
  ["logs [ID|NAME]", "Print a session's conversation, or the daemon log"],
  ["update", "Install the latest release (--check to only look)"],
];

const flags = [
  ["--bg [-n name]", "Launch a background session"],
  ["-p", "Print the response and exit"],
  ["--continue", "Continue the latest conversation here"],
  ["--resume [id]", "Pick or resume a conversation"],
  ["--settings FILE|JSON", "Model, provider and permissions for one conversation"],
  ["--setting-sources", "Limit which settings files supply permissions"],
  ["--bare", "Minimal mode"],
  ["--debug[=FILTER]", "Log API calls and events (--debug-file PATH)"],
  ["-w, --worktree [name]", "Start in its own git worktree"],
  ["--permission-prompt-tool", "Let an MCP tool answer permission prompts"],
  ["--tools LIST", "Offer only the named built-in tools"],
  ["--disallowedTools", "Take named tools away"],
];

const env = [
  ["ONLYBASH_PROVIDER", "Active provider (a key of providers, or an alias)"],
  ["ONLYBASH_MODEL", "Model for new agents"],
  ["ONLYBASH_API_KEY", "Key for the active provider"],
  ["ONLYBASH_BASE_URL", "Base URL for the active provider"],
  ["ONLYBASH_SERVER", "OnlyBash API URL instead of the per-user daemon"],
  ["ONLYBASH_API_ADDR", "Listen address of onlybash server"],
  ["ONLYBASH_DATA_DIR", "Where sessions and state are kept"],
  ["ONLYBASH_DB_URL", "Postgres URL (default: in memory)"],
  ["ONLYBASH_TRANSPORT", "memory or nats"],
  ["ONLYBASH_EXECUTOR", "local or docker"],
  ["ONLYBASH_API_TOKEN", "Bearer token for the API"],
  ["ONLYBASH_MODE", "Initial autonomy mode (guided|adaptive|autonomous)"],
  ["ONLYBASH_MAX_TURNS", "Cap on model turns per task"],
  ["ONLYBASH_MAX_OUTPUT_TOKENS", "Output cap per reply (default 128000)"],
  ["ONLYBASH_SUBAGENT_MODEL", "Model for new subagents"],
  ["ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH", "Subagent nesting allowed (default 4)"],
  ["ONLYBASH_AUTO_COMPACT_WINDOW", "Context window compaction works against"],
  ["ONLYBASH_SHELL", "Shell that runs bash commands (default /bin/sh)"],
  ["ONLYBASH_DISABLE_WEB_FETCH", "No web_fetch tool"],
  ["ONLYBASH_LOG_LEVEL", "debug, info, warn or error"],
];


const slashCommands = [
  ["/help", "Every command and key binding"],
  ["/model", "Provider and model picker"],
  ["/effort", "Reasoning effort"],
  ["/theme", "Light or dark TUI theme (setting theme)"],
  ["/statusline", "Configure the status line (setting statusLine)"],
  ["/keybindings", "Show or change key bindings"],
  ["/compact", "Summarise the conversation now"],
  ["/autocompact", "Auto-compaction window"],
  ["/context", "Context in use, split by category"],
  ["/usage, /cost", "Tokens and cost so far"],
  ["/memory", "Project memory"],
  ["/permissions", "Permission rules in effect"],
  ["/btw <q>", "Ask aside, without joining the conversation"],
  ["/recap", "Summarise what happened so far"],
  ["/rewind, /undo", "Rewind the conversation"],
  ["/resume", "Resume an earlier conversation"],
  ["/branch, /fork", "Branch the conversation"],
  ["/diff", "Show the working-tree diff"],
  ["/init", "Initialise a project"],
  ["/add-dir", "Add a directory to the workspace"],
  ["/copy", "Copy the last answer"],
  ["/export", "Export the conversation"],
  ["/rename", "Rename the session"],
  ["/background, /bg", "Move the session to the background"],
  ["/mcp", "MCP servers"],
  ["/skills", "Skills available"],
  ["/goal", "Set a goal"],
];

const endpoints = [
  ["POST", "/v1/agents", "Create an agent"],
  ["GET", "/v1/agents", "List agents (?name=, ?label=k=v)"],
  ["GET", "/v1/agents/{id}", "Fetch an agent"],
  ["PATCH", "/v1/agents/{id}", "Update fields (optimistic)"],
  ["DELETE", "/v1/agents/{id}", "Delete an agent"],
  ["GET", "/v1/models", "Every provider and its models"],
  ["POST", "/v1/tasks", "Submit a task"],
  ["GET", "/v1/tasks/{id}", "Fetch a task"],
  ["GET", "/v1/tasks/{id}/events", "SSE event stream"],
  ["POST", "/v1/agents/{id}/sessions", "Start a session"],
  ["GET", "/v1/sessions/{id}", "Session detail + meter"],
  ["GET", "/healthz", "Liveness (unauthenticated)"],
];

const agentExample = `POST /v1/agents
{
  "name": "research-agent",
  "description": "Autonomous research agent",
  "model": "claude-sonnet-5-5",
  "provider": "anthropic",
  "runtime": "freehand",
  "capabilities": ["bash", "web_search"],
  "execution": { "mode": "autonomous", "max_runtime": 3600, "max_budget": 5.0 }
}`;

const errorExample = `{
  "error": {
    "code": "not_found",
    "message": "agent not found",
    "request_id": "..."
  }
}`;

const ampExample = `{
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
}`;

export default function DocsPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-6xl">
        <SectionHeading
            as="h1"
          eyebrow="Documentation"
          title={
            <>
              Everything the <span className="text-gradient">API promises</span>, in
              one place.
            </>
          }
          description="A working reference for the CLI, the HTTP surface and the AMP wire format. The full specs live in docs/ in the repository."
        />

        <div className="mt-4">
          <CopyMarkdownButton slug="docs" />
        </div>

        <div className="mt-8 grid gap-4 lg:grid-cols-[220px_1fr]">
          <nav aria-label="Docs sections" className="lg:sticky lg:top-24 lg:self-start">
            <LiquidGlassCard className="p-3" sheen={false}>
              <ul className="space-y-1 text-sm">
                {[
                  ["#quickstart", "Quick start"],
                  ["#tools", "Tools"],
                  ["#cli", "CLI reference"],
                  ["#flags", "Flags"],
                  ["#slash", "Slash commands"],
                  ["#env", "Environment"],
                  ["#api", "HTTP API"],
                  ["#amp", "AMP protocol"],
                  ["#config", "Configuration"],
                  ["/guides", "Guides ↗"],
                ].map(([href, label]) => (
                  <li key={href}>
                    {href.startsWith("/") ? (
                      <Link
                        href={href}
                        className="block rounded-lg px-3 py-1.5 text-muted transition-colors hover:bg-foreground/[0.04] hover:text-foreground"
                      >
                        {label}
                      </Link>
                    ) : (
                      <a
                        href={href}
                        className="block rounded-lg px-3 py-1.5 text-muted transition-colors hover:bg-foreground/[0.04] hover:text-foreground"
                      >
                        {label}
                      </a>
                    )}
                  </li>
                ))}
              </ul>
            </LiquidGlassCard>
          </nav>

          <div className="min-w-0 space-y-12">
            <section id="quickstart" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Quick start
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                Install the binary, give it a model, and open the TUI. Bare{" "}
                <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[12px] text-foreground">
                  onlybash
                </code>{" "}
                starts a per-user daemon on demand, so every window shares sessions
                and agents.
              </p>
              <div className="mt-5 space-y-3">
                <CodeBlock
                  code={`curl -fsSL https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh | sh
onlybash auth login chatgpt    # or: export ANTHROPIC_API_KEY=sk-ant-...
onlybash                       # the TUI
onlybash -p "list the Go files"  # one-shot, prints and exits
onlybash --bg "run the test suite" &  # background session`}
                  label="terminal"
                  prompt="$"
                />
                <CodeBlock
                  code={`onlybash agent create --name research-agent --mode autonomous
onlybash task submit --agent research-agent "Explain the CAP theorem"
onlybash task watch tsk_...
onlybash run "Summarise README.md in three bullets"`}
                  label="scripting the daemon"
                  prompt="$"
                />
              </div>
            </section>

            <section id="tools" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Tools
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                A short, fixed tool set — plus MCP tools when you add servers.
                Nothing else is wired into the runtime.
              </p>
              <LiquidGlassCard className="mt-5 overflow-hidden p-0" sheen={false}>
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-[var(--glass-border-2)] text-[11px] uppercase tracking-[0.12em] text-muted">
                      <th className="px-4 py-3 font-medium">Tool</th>
                      <th className="px-4 py-3 font-medium">What it does</th>
                    </tr>
                  </thead>
                  <tbody>
                    {[
                      ["bash", "Run a shell command now, or background it."],
                      ["shell_output", "Read output from a backgrounded command."],
                      ["kill_shell", "Stop a backgrounded command."],
                      ["read", "Read a file in the workspace."],
                      ["write", "Create or replace a file."],
                      ["edit", "Change part of a file in place."],
                      ["transcript", "Edit the model's own working memory."],
                      ["task", "Delegate to a narrower child agent (subagent)."],
                      ["send_message", "Deliver a message to another session."],
                      ["ask_user_question", "Pause and ask a human instead of guessing."],
                      ["exit_plan_mode", "Leave planning and start executing."],
                      ["web_fetch", "Fetch a URL and read it."],
                      ["web_search", "Search the web when a task needs it."],
                      ["skill", "Load a SKILL.md the project provides."],
                      ["finish", "In guided mode, end the run with an answer."],
                    ].map(([name, desc]) => (
                      <tr key={name} className="border-b border-[var(--glass-border-2)] last:border-0">
                        <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[12px] text-foreground">
                          {name}
                        </td>
                        <td className="px-4 py-2.5 text-[13px] text-muted">{desc}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </LiquidGlassCard>
            </section>

            <section id="cli" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                CLI reference
              </h2>
              <LiquidGlassCard className="mt-5 overflow-hidden p-0" sheen={false}>
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-[var(--glass-border-2)] text-[11px] uppercase tracking-[0.12em] text-muted">
                      <th className="px-4 py-3 font-medium">Command</th>
                      <th className="px-4 py-3 font-medium">What it does</th>
                    </tr>
                  </thead>
                  <tbody>
                    {cli.map(([cmd, desc]) => (
                      <tr key={cmd} className="border-b border-[var(--glass-border-2)] last:border-0">
                        <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[12px] text-foreground">
                          {cmd}
                        </td>
                        <td className="px-4 py-2.5 text-[13px] text-muted">{desc}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </LiquidGlassCard>
            </section>

            <section id="flags" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Flags
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                Global flags may follow a session id, as in{" "}
                <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[12px] text-foreground">
                  onlybash logs ID --server URL
                </code>
                .
              </p>
              <LiquidGlassCard className="mt-5 overflow-hidden p-0" sheen={false}>
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-[var(--glass-border-2)] text-[11px] uppercase tracking-[0.12em] text-muted">
                      <th className="px-4 py-3 font-medium">Flag</th>
                      <th className="px-4 py-3 font-medium">What it does</th>
                    </tr>
                  </thead>
                  <tbody>
                    {flags.map(([name, desc]) => (
                      <tr key={name} className="border-b border-[var(--glass-border-2)] last:border-0">
                        <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[12px] text-foreground">
                          {name}
                        </td>
                        <td className="px-4 py-2.5 text-[13px] text-muted">{desc}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </LiquidGlassCard>
            </section>

            <section id="slash" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Slash commands
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                In the TUI, <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[12px] text-foreground">/</code>{" "}
                opens the command menu. <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[12px] text-foreground">! command</code>{" "}
                on an empty prompt runs a shell line and feeds it back to the model.
              </p>
              <div className="mt-5 grid gap-2 sm:grid-cols-2">
                {slashCommands.map(([name, desc]) => (
                  <div
                    key={name}
                    className="rounded-xl border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3 py-2"
                  >
                    <p className="font-mono text-[11.5px] font-medium text-foreground">{name}</p>
                    <p className="mt-0.5 text-[12px] text-muted">{desc}</p>
                  </div>
                ))}
              </div>
            </section>

            <section id="env" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Environment
              </h2>
              <p className="mt-3 text-sm leading-7 text-muted">
                Environment variables override every settings file. Settings layer
                as user, project and managed files, like Claude Code.
              </p>
              <div className="mt-5 grid gap-2 sm:grid-cols-2">
                {env.map(([k, v]) => (
                  <div
                    key={k}
                    className="rounded-xl border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3 py-2"
                  >
                    <p className="font-mono text-[11.5px] text-foreground">{k}</p>
                    <p className="mt-0.5 text-[12px] text-muted">{v}</p>
                  </div>
                ))}
              </div>
            </section>

            <section id="api" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                HTTP API
              </h2>
              <p className="mt-3 text-sm leading-7 text-muted">
                Base path <code className="font-mono text-foreground font-semibold">/v1</code>. All
                bodies are JSON. When{" "}
                <code className="font-mono text-foreground font-semibold">ONLYBASH_API_TOKEN</code>{" "}
                is set, every request sends{" "}
                <code className="font-mono text-foreground font-semibold">Authorization: Bearer</code>.
              </p>

              <LiquidGlassCard className="mt-5 overflow-hidden p-0" sheen={false}>
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="border-b border-[var(--glass-border-2)] text-[11px] uppercase tracking-[0.12em] text-muted">
                      <th className="px-4 py-3 font-medium">Method</th>
                      <th className="px-4 py-3 font-medium">Path</th>
                      <th className="hidden px-4 py-3 font-medium sm:table-cell">Description</th>
                    </tr>
                  </thead>
                  <tbody>
                    {endpoints.map(([m, p, d]) => (
                      <tr key={`${m}${p}`} className="border-b border-[var(--glass-border-2)] last:border-0">
                        <td className="whitespace-nowrap px-4 py-2.5">
                          <span className="rounded-md border border-[var(--glass-border-2)] bg-surface-alt px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                            {m}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[12px] text-foreground/85">
                          {p}
                        </td>
                        <td className="hidden px-4 py-2.5 text-[12.5px] text-muted sm:table-cell">
                          {d}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </LiquidGlassCard>

              <div className="mt-3 grid gap-3 lg:grid-cols-2">
                <CodeBlock code={agentExample} label="create an agent" />
                <CodeBlock code={errorExample} label="error shape" />
              </div>
            </section>

            <section id="amp" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                AMP protocol
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                One transport-independent envelope for the session fabric. Delivery is
                at least once; consumers claim an idempotency key before applying side
                effects.
              </p>
              <div className="mt-5">
                <CodeBlock code={ampExample} label="agent message protocol v1.0" />
              </div>
            </section>

            <section id="config" className="scroll-mt-28">
              <h2 className="font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground">
                Configuration
              </h2>
              <p className="mt-3 max-w-2xl text-sm leading-7 text-muted">
                Providers are data. Each entry names an{" "}
                <code className="font-mono text-foreground font-semibold">api</code>, a{" "}
                <code className="font-mono text-foreground font-semibold">baseUrl</code> and its key —
                add or override them in settings.json.
              </p>
              <LiquidGlassCard className="mt-4 p-4" sheen={false}>
                <p className="text-[13px] leading-6 text-muted">
                  Step-by-step:{" "}
                  <Link href="/guides/configuration" className="text-foreground underline decoration-foreground/30 underline-offset-2">
                    configuration management
                  </Link>
                  ,{" "}
                  <Link href="/guides/local-provider" className="text-foreground underline decoration-foreground/30 underline-offset-2">
                    adding a local provider
                  </Link>
                  ,{" "}
                  <Link href="/guides/new-provider" className="text-foreground underline decoration-foreground/30 underline-offset-2">
                    adding a new provider
                  </Link>
                  ,{" "}
                  <Link href="/guides/connect-provider" className="text-foreground underline decoration-foreground/30 underline-offset-2">
                    connecting Anthropic, OpenAI and the rest
                  </Link>
                  .
                </p>
              </LiquidGlassCard>
              <div className="mt-5">
                <CodeBlock
                  label="settings.json"
                  code={`{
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
}`}
                  prompt=""
                />
              </div>
            </section>
          </div>
        </div>
      </div>
    </div>
  );
}

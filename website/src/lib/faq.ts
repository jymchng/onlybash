import { INSTALL_URL, REPO_GO_MODULE } from "./site";
import { providers } from "./providers";

/**
 * Answer-engine content: the questions people actually ask about OnlyBash,
 * with direct answers first.
 *
 * AEO (answer engine optimisation) wants three things this file provides:
 *   1. a short, direct answer that stands alone (so an engine can quote it),
 *   2. elaboration a human can read, and
 *   3. FAQPage structured data, generated from the same source so the page
 *      and the markup can never drift.
 *
 * Keep answers accurate to the repository; they are also exported to
 * /llms.txt via /llms-full.txt.
 */

export interface QA {
  /** The question, phrased as a person would search it. */
  q: string;
  /** The direct answer: one or two sentences, no preamble. */
  a: string;
  /** Optional detail shown under the answer, and in llms-full.txt. */
  detail?: string[];
}

export const faqs: QA[] = [
  {
    q: "What is OnlyBash?",
    a: "OnlyBash is autonomous agent infrastructure written in Go: an Agent API over a deliberately minimal runtime, wired together by a distributed session fabric.",
    detail: [
      "It gives a language model a shell, a small fixed tool set, a sandbox, a budget and an editable transcript, and lets the model decide how to work. Limits are enforced by infrastructure — the executor, the resource meter and approvals — rather than by prompting.",
    ],
  },
  {
    q: "How is OnlyBash different from Claude Code or Codex?",
    a: "OnlyBash uses the same terminal-agent model but adds an HTTP Agent API, a per-user daemon that keeps sessions alive, and a fabric that lets a session on one machine delegate to a session on another.",
    detail: [
      "It reads Claude Code's settings.json, SKILL.md skills and .mcp.json MCP servers, so an existing Claude Code setup works unchanged. Models come from whichever provider you configure, including local ones.",
    ],
  },
  {
    q: "Can OnlyBash run local models with no API key?",
    a: "Yes. Ollama, LM Studio, vLLM and llama.cpp are built in, and any OpenAI-compatible server on your machine can be added with auth: none and local: true.",
    detail: [
      "No key is needed because the server is yours. Point baseUrl at http://localhost:11434/v1 (Ollama) or the equivalent, and /model lists whatever the server reports.",
    ],
  },
  {
    q: "Which model providers does OnlyBash support?",
    a: `${providers.length} are built in, including Anthropic, OpenAI, the ChatGPT subscription, Google Gemini, xAI, Mistral, DeepSeek, Groq, OpenRouter, Azure OpenAI, Ollama and LM Studio.`,
    detail: [
      "Providers are data, not code: each is an entry in settings.json under providers, with an api (openai, anthropic or codex), a baseUrl and a key. You can add or override any of them, or disable one you do not use.",
    ],
  },
  {
    q: "Is OnlyBash free and open source?",
    a: "Yes. OnlyBash is open source under the Apache-2.0 licence, with binaries for Linux, macOS and Windows on amd64 and arm64.",
    detail: [
      "Model usage is billed by whichever provider you choose. Local models cost nothing beyond your hardware.",
    ],
  },
  {
    q: "How do I install OnlyBash?",
    a: "Run the installer script, or use go install with Go 1.26 or newer.",
    detail: [
      `curl -fsSL ${INSTALL_URL} | sh downloads the latest release, verifies it against checksums.txt and installs to ~/.local/bin. From source: go install ${REPO_GO_MODULE}/cmd/onlybash@latest. Update later with onlybash update.`,
    ],
  },
  {
    q: "How does OnlyBash keep agents safe?",
    a: "Agents run in a sandbox with a per-session workspace, CPU, memory and PID limits, optional network access and an environment allow-list, and every token, dollar and turn is metered against a budget.",
    detail: [
      "Sensitive actions can require approval before they run, and a subagent never inherits the parent's transcript, credentials or permissions. Permission rules can deny specific tools or paths.",
    ],
  },
  {
    q: "Can OnlyBash connect to other agents and sessions?",
    a: "Yes. A session can delegate to a subagent, message another session, or reach an agent on a different machine through the session fabric.",
    detail: [
      "Delivery is at-least-once with idempotency keys, and addressing is location-transparent: you address an agent, not a socket.",
    ],
  },
  {
    q: "Does OnlyBash work with MCP servers and skills?",
    a: "Yes. OnlyBash reads Claude Code's MCP configuration and SKILL.md skills, so both work without changes.",
    detail: [
      "Add a server with onlybash mcp add, list them with onlybash mcp list, and project (.mcp.json) servers run only once approved.",
    ],
  },
  {
    q: "What is the Agent API?",
    a: "A JSON over HTTP interface for creating and driving agents: /v1/agents, /v1/tasks, /v1/sessions and an SSE event stream, with agents that carry identity, tasks, artifacts and approvals.",
    detail: [
      "An agent definition states identity and boundaries only — never a workflow. Tasks move through a checked state machine, and every change is recorded as an event.",
    ],
  },
];

/** A one-paragraph description an engine can lift whole. */
export const ONE_LINER =
  "OnlyBash is open-source autonomous agent infrastructure in Go. It gives a language model a shell, a small fixed tool set, a sandbox and a budget, exposes them through an HTTP Agent API, and connects sessions across machines with a distributed fabric.";

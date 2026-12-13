<a id="onlybash"></a>

<p align="center">
  <img src="assets/logos/onlybash-mark.png" alt="" width="96" height="96">
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logos/onlybash-wordmark-dark.png">
    <img src="assets/logos/onlybash-wordmark-light.png" alt="OnlyBash" width="260">
  </picture>
</p>

<p align="center">
  <strong>Autonomous agent infrastructure in Go</strong><br>
  An Agent API over a model-first runtime, wired together by a distributed session fabric.<br>
  <a href="https://onlybash.uvwx.ai"><strong>onlybash.uvwx.ai</strong></a>
</p>

<p align="center">
  <a href="https://github.com/jymchng/onlybash/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/jymchng/onlybash/ci.yml?branch=main&label=CI&logo=githubactions&logoColor=white"></a>
  <a href="https://github.com/jymchng/onlybash/releases"><img alt="Release" src="https://img.shields.io/github/v/release/jymchng/onlybash?label=release&sort=semver&logo=github"></a>
  <a href="https://github.com/jymchng/onlybash/commits/main"><img alt="Last commit" src="https://img.shields.io/github/last-commit/jymchng/onlybash/main?logo=git&logoColor=white"></a>
  <a href="https://github.com/jymchng/onlybash"><img alt="Commit activity" src="https://img.shields.io/github/commit-activity/m/jymchng/onlybash?label=commits/mo"></a>
  <a href="LICENSE"><img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?logo=apache"></a>
  <a href="https://go.dev"><img alt="Go 1.26+" src="https://img.shields.io/badge/go-1.26%2B-00add8?logo=go&logoColor=white"></a>
  <a href="https://goreportcard.com/report/github.com/jymchng/onlybash"><img alt="Go Report Card" src="https://goreportcard.com/badge/github.com/jymchng/onlybash"></a>
</p>

<p align="center">
  <a href="https://github.com/jymchng/onlybash/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/jymchng/onlybash?style=flat&logo=github&label=stars"></a>
  <a href="https://github.com/jymchng/onlybash/network/members"><img alt="Forks" src="https://img.shields.io/github/forks/jymchng/onlybash?style=flat&logo=github&label=forks"></a>
  <a href="https://github.com/jymchng/onlybash/issues"><img alt="Issues" src="https://img.shields.io/github/issues/jymchng/onlybash?logo=github&label=issues"></a>
  <a href="https://github.com/jymchng/onlybash/pulls"><img alt="Pull requests" src="https://img.shields.io/github/issues-pr/jymchng/onlybash?logo=github&label=pulls"></a>
  <a href="https://github.com/jymchng/onlybash/graphs/contributors"><img alt="Contributors" src="https://img.shields.io/github/contributors/jymchng/onlybash?logo=github&label=contributors"></a>
  <a href="https://github.com/jymchng/onlybash/blob/main/SECURITY.md"><img alt="Security policy" src="https://img.shields.io/badge/security-policy-1d1d1f"></a>
</p>

<p align="center">
  <a href="https://onlybash.uvwx.ai"><img alt="Website" src="https://img.shields.io/badge/website-onlybash.uvwx.ai-1d1d1f?logo=googlechrome&logoColor=white"></a>
  <a href="https://onlybash.uvwx.ai/docs"><img alt="Docs" src="https://img.shields.io/badge/docs-architecture_%C2%B7_api_%C2%B7_tui-6e6e73"></a>
  <a href="https://onlybash.uvwx.ai/guides"><img alt="Guides" src="https://img.shields.io/badge/guides-providers_%C2%B7_config-6e6e73"></a>
  <a href="https://onlybash.uvwx.ai/faq"><img alt="FAQ" src="https://img.shields.io/badge/FAQ-answers-6e6e73"></a>
  <a href="https://onlybash.uvwx.ai/llms.txt"><img alt="llms.txt" src="https://img.shields.io/badge/llms.txt-machine_readable-6e6e73"></a>
</p>

<p align="center">
  <img alt="Platforms: Linux, macOS, Windows" src="https://img.shields.io/badge/platforms-linux_%C2%B7_macos_%C2%B7_windows-1d1d1f">
  <img alt="Architectures: amd64, arm64" src="https://img.shields.io/badge/arch-amd64_%C2%B7_arm64-1d1d1f">
  <a href="https://onlybash.uvwx.ai/#providers"><img alt="Providers: 21" src="https://img.shields.io/badge/providers-21-1d1d1f"></a>
  <img alt="MCP" src="https://img.shields.io/badge/MCP-supported-1d1d1f">
  <img alt="Sandbox: local or Docker" src="https://img.shields.io/badge/sandbox-local_%C2%B7_docker-1d1d1f">
  <img alt="Transport: memory or NATS" src="https://img.shields.io/badge/transport-memory_%C2%B7_nats-1d1d1f">
  <a href="https://github.com/jymchng/onlybash/blob/main/CHANGELOG.md"><img alt="Semantic Versioning" src="https://img.shields.io/badge/semver-2.0.0-1d1d1f"></a>
  <a href="https://github.com/jymchng/onlybash/blob/main/CONTRIBUTING.md"><img alt="PRs welcome" src="https://img.shields.io/badge/PRs-welcome-1d1d1f"></a>
</p>

> Standardise how agents communicate, but do not standardise how they think or execute.

OnlyBash gives a model a shell, a short tool set, a sandbox, a budget and an
editable transcript. It does not hand it a workflow. Limits are enforced by
infrastructure — the executor, the meter and approvals — not by prompting.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh | sh
```

The installer downloads the latest [release](https://github.com/jymchng/onlybash/releases)
for your OS and architecture, verifies it against `checksums.txt`, and puts
`onlybash` in `~/.local/bin`. Later: `onlybash update`.

From source (Go 1.26+):

```sh
go install github.com/jymchng/onlybash/cmd/onlybash@latest
```

## Quick start

```sh
onlybash auth login chatgpt      # or: export ANTHROPIC_API_KEY=sk-ant-...
onlybash "Explain how this project starts"
```

Bare `onlybash` opens the TUI. A per-user daemon starts on demand and keeps your
conversations available after you close the client.

| Task | Command |
| --- | --- |
| Print an answer in a script | `git diff --cached \| onlybash -p "Summarise this"` |
| Continue the last conversation here | `onlybash --continue` |
| Run in the background | `onlybash --bg -n review "Review the staged diff"` |
| Reattach by name | `onlybash attach review` |
| Pick a past conversation | `onlybash --resume` |
| Inspect the daemon | `onlybash status` |

## What it is

Three ideas, one binary:

- **Agent API** — agents are programmable services with identity, tasks, events,
  artifacts and approvals (`POST /v1/agents`, SSE event streams).
- **Runtime** — a short system prompt, a general-purpose `bash` tool,
  an editable `transcript.json` and a resource meter. The model chooses its
  strategy.
- **Session fabric (DASF)** — location-transparent, at-least-once messaging, so
  a session on one machine can delegate to a session on another.

## Tools

Exactly these, plus any MCP servers you add:

| Tool | Purpose |
| --- | --- |
| `bash`, `shell_output`, `kill_shell` | Run a command (and read, create and change files), read or stop a background one |
| `transcript` | Edit the model's own working memory |
| `task` | Delegate to a narrower child agent |
| `send_message` | Message another session |
| `ask_user_question` | Ask a human instead of guessing |
| `web_fetch`, `web_search` | Read a URL, search the web |
| `skill` | Load a project `SKILL.md` |

## Configuration

Settings live in `~/.onlybash` and follow Claude Code's `settings.json` format,
layered user → project → managed, with `ONLYBASH_*` environment variables
winning. Providers are data: an entry under `"providers"` with an `api`, a
`baseUrl` and a key.

```json
{
  "provider": "gw",
  "model": "gpt-6-luna",
  "providers": {
    "gw": { "api": "openai", "baseUrl": "http://localhost:4000/v1", "apiKeyEnv": "GW_KEY", "discoverModels": true }
  }
}
```

22 providers are built in — Anthropic, OpenAI, ChatGPT, Gemini, xAI, OpenRouter,
Azure, Ollama, LM Studio, vLLM and more.

**Guides:** [setup recipes](docs/config-guide.md) ·
[questions answered](docs/guides/questions-answered.md) ·
[configuration](docs/configuration.md) ·
[local providers](docs/configuration.md#providers-are-settings) ·
[adding a provider](docs/configuration.md#add-a-provider).

## Skills and MCP

Claude Code's skill and MCP files work unchanged.

```sh
onlybash mcp add files npx -y @modelcontextprotocol/server-filesystem .
onlybash mcp list
onlybash skills
```

## Development

```sh
make test     # go test -race ./...
make lint     # go vet + gofmt check
make build    # ./bin/onlybash
make e2e      # end-to-end suite with a fake model
```

## Layout

```
cmd/onlybash      CLI controllers: TUI, server, auth, config, agent, task, session
internal/runtime  Model loop, tools, workspace, meter
internal/api      HTTP Agent API, SSE, auth
internal/fabric   Session registry, transports, routing
internal/sandbox  Local and Docker executors
internal/store    Memory and PostgreSQL persistence
internal/tui      Terminal client
internal/model    OpenAI-compatible, Anthropic, ChatGPT Codex
docs/             Architecture, API, protocol and TUI specs
```

## Documentation

[Architecture](docs/ARCHITECTURE.md) · [API](docs/api.md) ·
[Protocol](docs/protocol.md) · [TUI](docs/tui.md) ·
[Configuration](docs/configuration.md) · [Deployment](docs/DEPLOYMENT.md) ·
[Contributing](CONTRIBUTING.md)

## License

Apache-2.0. See [LICENSE](LICENSE).

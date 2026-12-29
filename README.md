<a id="onlybash"></a>

<p align="center">
  <img src="assets/logos/onlybash-mark.png" alt="" width="96" height="96">
</p>

<p align="center">
  <img src="assets/logos/onlybash-wordmark.png" alt="OnlyBash" width="340">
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
  <a href="https://onlybash.uvwx.ai/#providers"><img alt="Providers: 24" src="https://img.shields.io/badge/providers-24-1d1d1f"></a>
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
curl -fsSL https://onlybash.uvwx.ai/install.sh | sh
```

Without `curl`: `wget -qO- https://onlybash.uvwx.ai/install.sh | sh`.

<<<<<<< ours
The installer downloads the latest [release](https://github.com/jymchng/onlybash/releases)
for your OS and architecture, verifies it against `checksums.txt`, and puts
`onlybash` in `~/.local/bin`. Later: `onlybash update`. To remove it:

```sh
onlybash stop && rm ~/.local/bin/onlybash
rm -rf ~/.onlybash     # also your settings, keys and conversations
```

On Windows: [three steps](docs/windows.md).

From source (Go 1.26+):
||||||| base
The installer downloads the latest [release](https://github.com/jymchng/onlybash/releases)
for your OS and architecture, verifies it against `checksums.txt`, and puts
`onlybash` in `~/.local/bin`. Later: `onlybash update`. To remove it:

```sh
onlybash stop && rm ~/.local/bin/onlybash
rm -rf ~/.onlybash     # also your settings, keys and conversations
```

From source (Go 1.26+):
=======
The installer checks the [release](https://github.com/jymchng/onlybash/releases)
against `checksums.txt` and puts `onlybash` in `~/.local/bin`. With Go 1.26 or
later you can build it yourself:
>>>>>>> theirs

```sh
go install github.com/jymchng/onlybash/cmd/onlybash@latest
```

## Quick start

In the folder of your project:

```sh
onlybash
```

The first time it asks which model to use: a ChatGPT plan, an API key, or a
model server on your computer. A key in the environment, such as
`ANTHROPIC_API_KEY`, is found by itself. In a git repository it also asks once
whether you trust it. Then write what you want, for example `Explain how this
project starts`.

| You want to | |
| --- | --- |
| stop what runs | `Esc` |
| go back, also with the files | `/rewind` |
| see what it cost | `/usage` |
| continue the last conversation here, or an older one | `onlybash --continue`, `onlybash --resume` |
| use another model | `/model` |
| see all keys and commands | `/help` |

If something fails, the message says what to run, and `onlybash doctor` tests
the key and the connection. More answers: [questions](docs/guides/questions-answered.md).

From the shell and in scripts:

| Task | Command |
| --- | --- |
| Print an answer in a script | `git diff --cached \| onlybash -p "Summarise this"` |
| Review pull requests and explain failed CI runs | [GitHub Action](docs/github-action.md) |
| Run OnlyBash from your own program, with its permission questions | [Programs that run OnlyBash](docs/programs.md) |
| Run in the background | `onlybash --bg -n review "Review the staged diff"`, in a repository that you trust (`onlybash trust`) |
| Reattach by name | `onlybash attach review` |
| Read and answer from a browser or your phone | `onlybash web` ([how to reach it safely](docs/web.md#from-a-phone)) |
| Sign in without the question | `onlybash auth login codex` (your ChatGPT plan), `onlybash auth login anthropic` (a key) |
| Choose between several providers | `onlybash config providers`, then `onlybash config set provider NAME` |
| Inspect the daemon, which keeps conversations when you close the window | `onlybash status` |
| Update | `onlybash update` |

An OnlyBash account is optional, and separate from the model provider:
[docs/account.md](docs/account.md).

To remove OnlyBash:

```sh
onlybash stop && rm ~/.local/bin/onlybash
rm -rf ~/.onlybash     # also your settings, keys and conversations
```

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

The agent reads and changes files with `bash`; there is no tool of its own for
that. Others start subagents and sessions, ask you, search the web and look at
pictures: [all tools](docs/reference.md#tools). MCP servers add their own.

## Configuration

Settings live in `~/.onlybash` and follow Claude Code's `settings.json` format,
layered user → project → local → managed, with `ONLYBASH_*` environment variables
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

24 providers are built in: Anthropic, [Amazon Bedrock](docs/config-guide.md#amazon-bedrock),
[Google Cloud (Vertex AI)](docs/config-guide.md#google-cloud-vertex-ai), OpenAI, ChatGPT, Gemini, xAI, OpenRouter,
[Azure and Microsoft Foundry](docs/config-guide.md#azure), Ollama, LM Studio, vLLM and more. A local server that runs shows up in
`/model` by itself.

**Guides:** [setup recipes](docs/config-guide.md) ·
[questions answered](docs/guides/questions-answered.md) ·
[configuration](docs/configuration.md) ·
[local providers](docs/configuration.md#providers-are-settings) ·
[adding a provider](docs/configuration.md#add-a-provider).

## Skills and MCP

OnlyBash reads Claude Code's skills, commands, subagents and `.mcp.json` where they are.
`/import` [brings over](docs/skills-and-mcp.md#importing-from-claude-code-codex-gemini-cli-and-cursor) what else you set up for
Claude Code (settings, permissions, hooks, servers, notes), and for Codex, Gemini CLI or Cursor. It asks first and copies no key.
[What is the same and what is not](docs/parity.md).
In a monorepo, the skills and instruction files of a folder count from the first
command that uses a file there.

```sh
onlybash mcp add files npx -y @modelcontextprotocol/server-filesystem .   # this server needs Node.js
onlybash mcp list
```

A skill is a folder with a `SKILL.md`. The agent uses it when the description
fits, and `/greet` runs it:

```sh
mkdir -p .claude/skills/greet
cat > .claude/skills/greet/SKILL.md <<'EOF'
---
description: Greets a new person in the project
---
Say hello, and name the three files to read first.
EOF
onlybash skills
```

## Documentation

[All documents](docs/README.md) · [Commands and tools](docs/reference.md) ·
[TUI](docs/tui.md) · [Configuration](docs/configuration.md) ·
[Permissions](docs/configuration.md#permissions) · [On Windows](docs/windows.md) ·
[Compared with Claude Code](docs/parity.md) ·
[Architecture](docs/ARCHITECTURE.md) · [API](docs/api.md) ·
[Protocol](docs/protocol.md) · [Deployment](docs/DEPLOYMENT.md) ·
[Contributing](CONTRIBUTING.md)

## License

Apache-2.0. See [LICENSE](LICENSE).

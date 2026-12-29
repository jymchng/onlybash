# OnlyBash documentation

New here? [Install it and start](../README.md#install), then:

| You ask | Answer |
| --- | --- |
| How do I sign in, or use a local model? | [Sign in](config-guide.md#chatgpt-sign-in), [Ollama and LM Studio](guides/questions-answered.md#how-do-i-use-my-local-models-ollama-lm-studio) |
| The first start fails. What now? | [What to do](guides/questions-answered.md#the-first-start-fails-what-do-i-do) |
| Why does it ask whether I trust the repository? | [Trust](guides/questions-answered.md#repository-trust) |
| How do I undo what it changed? | [Undo](guides/questions-answered.md#how-do-i-undo-the-files-a-turn-changed) |
| What did it cost? | [Spending](guides/questions-answered.md#spending) |
| Where is my conversation? | `onlybash --resume` lists those of this folder |

## All documents

| Document | Read it when |
| --- | --- |
| [Quick start](../README.md#quick-start) | You want to start a conversation or pipe input to a model. |
| [config-guide.md](config-guide.md) | You are signing in, selecting a model or connecting a gateway: short recipes. |
| [configuration.md](configuration.md) | You want every setting: providers, permissions, sandbox, hooks, memory, budgets. |
| [providers.md](providers.md) | You want to know what a provider was checked against, and how the providers differ. |
| [env-vars.md](env-vars.md) | You want to know which environment variables count. |
| [guides/questions-answered.md](guides/questions-answered.md) | You have a question somebody may have asked before. |
| [account.md](account.md) | You want to sign in with Google or GitHub, or use OnlyBash in CI. |
| [network.md](network.md) | You are behind a company proxy, or your company has its own certificates. |
| [monitoring.md](monitoring.md) | You want usage and cost of a team in your own OpenTelemetry collector. |
| [programs.md](programs.md) | You are writing a program, an editor plugin or a CI job that runs OnlyBash. |
| [reference.md](reference.md) | You want the list of every command, slash command and tool. |
| [workflows.md](workflows.md) | You want a script to start many agents and combine their answers. |
| [tui.md](tui.md) | You want to resume a session, follow a goal or navigate the agents hub. |
| [tui-reference.md](tui-reference.md) | You want to see how Claude Code's terminal looked when OnlyBash's was made. |
| [plugins.md](plugins.md) | You want to install a plugin or a marketplace, or write one. |
| [agents.md](agents.md) | You want to describe a subagent in a file. |
| [skills-and-mcp.md](skills-and-mcp.md) | You want to load a skill or connect an MCP server. |
| [web.md](web.md) | You want to read and answer conversations in a browser or on a phone. |
| [web-tools.md](web-tools.md) | You want to know how the agent searches and reads the web. |
| [parity.md](parity.md) | You come from Claude Code and want to know what is the same, different or missing. |
| [i18n.md](i18n.md) | You want the terminal interface in German, or to translate it. |
| [output-styles.md](output-styles.md) | You want shorter answers, explanations, or a role and tone of your own. |
| [github-action.md](github-action.md) | You want reviews of pull requests, or notes on failed CI runs, from GitHub Actions. |
| [prompts.md](prompts.md) | You want to read or change what OnlyBash tells the model: system prompt, tool and parameter descriptions. |
| [ARCHITECTURE.md](ARCHITECTURE.md) | You need the layer model, invariants or the task state machine. |
| [AGENT_LIFECYCLE.md](AGENT_LIFECYCLE.md) | You want one task traced end to end through the code. |
| [api.md](api.md) | You are calling or changing the HTTP Agent API. |
| [protocol.md](protocol.md) | You are touching the AMP envelope, routing or delivery semantics. |
| [control-socket.md](control-socket.md) | You want another program to write to a running session. |
| [windows.md](windows.md) | You use OnlyBash on Windows. |
| [OPERATIONS.md](OPERATIONS.md) | You are running OnlyBash and something is wrong. |
| [DEPLOYMENT.md](DEPLOYMENT.md) | You are packaging or scaling OnlyBash. |
| [EXTENDING.md](EXTENDING.md) | You are adding a tool, provider, transport or executor. |
| [DECISIONS.md](DECISIONS.md) | You are asking "why was it built this way?". |
| [BRANCHING.md](BRANCHING.md) | You are integrating work or cutting a release. |
| [IMPLEMENTATION.md](IMPLEMENTATION.md) | You are implementing a package and need the contract. |
| [prds/](prds/README.md) | You are planning work from the PRDs: performance (000–007), session spawning in waves (008–016), `/goal-max` in waves (017–027). |

## The idea in one paragraph

OnlyBash standardises how agents communicate — identity, sessions, tasks, events,
delegation, artifacts, approval — and refuses to standardise how they think.
The runtime gives each session a model, a short system prompt, one
general-purpose Bash tool, an editable transcript and a resource meter. The
model picks the strategy; the infrastructure enforces the boundaries with
sandboxes, budgets, leases and audit events.

## Three source documents

1. *The Bitter Lesson Comes to Agent Harnesses* — fewer instructions,
   general tools, editable memory.
2. *Autonomous Agent API* — the Agent API + runtime + infrastructure layering and
   the three autonomy modes.
3. *Distributed Agent Session Fabric* — agent ≠ session, AMP, leases,
   at-least-once delivery, location transparency.

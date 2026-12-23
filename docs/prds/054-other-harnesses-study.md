# PRD-054: What other coding harnesses do that OnlyBash does not

Status: study · Wave: — · Enables: 055–068, 072–074 ([update of 2026-12-23](#update-2026-12-23))

Six coding agents were studied on 2026-12-22 for powerful features OnlyBash
(v0.8.140) lacks and can take without giving up the minimal harness. This
page maps the findings to PRDs 055–068; mechanics and sources are in the
research notes.

## Products

| Product | Version studied | How | Note |
| --- | --- | --- | --- |
| DeepSeek Harness (`deepseek-ai/deepseek-harness`) | v0.3.0-rc.4 | source, MIT | [research](../../research/deepseek-harness/README.md) |
| Claude Code | 2.1.355 | official docs and changelog | [research](../../research/claude-code-features/README.md) |
| OpenAI Codex | rust-v0.179.0 | source, Apache-2.0 | [research](../../research/codex/README.md) |
| Agnes Code (Agnes AI) | 2.0.3 | user docs; mechanics from Agnes Harness (open source), which Agnes says powers it | [research](../../research/agnes-code/README.md) |
| Kiro (AWS) | CLI 3.13.0, IDE 1.7.54 | official docs and changelog | [research](../../research/kiro/README.md) |
| Qoder (Alibaba) | CLI 1.2.3 | official docs, changelog, npm metadata | [research](../../research/qoder/README.md) |

None of the products was run. Behaviour of the closed ones is what their
vendors document, not what was observed.

## Findings

| # | Finding in OnlyBash today | PRD |
| --- | --- | --- |
| F1 | Model reasoning is dropped, while DeepSeek documents that tool requests must send it back | 055 |
| F2 | Some model calls never reach the budget meter, and a USD budget cannot trip for a model without a price | 056 |
| F3 | Compaction sends a fresh request, so it pays full price for a prefix the provider has cached | 057 |
| F4 | A `hooks` settings key is accepted and ignored; nothing can observe or gate a run from outside | 058 |
| F5 | `/rewind` restores the conversation but not the files | 059 |
| F6 | The local executor ignores the network, CPU, memory and PID limits without saying so | 060 |
| F7 | Approval is all or nothing: a command cannot run contained first and ask only for more | 061 |
| F8 | A crash in the middle of a tool call leaves the model unaware that the call may have run | 062 |
| F9 | Nothing starts a run at a time | 063 |
| F10 | goal-max accepts a goal as done on prose evidence | 064 |
| F11 | A background command reports only its end, and only an open TUI wakes an idle session | 065 |
| F12 | Subagents cannot be defined in files | 066 |
| F13 | Instruction files below the project root are invisible to the model until it finds them | 067 |
| F14 | Every MCP tool schema is in every request | 068 |

## Principles

1. **Opt-in or invisible.** An ordinary run behaves as before unless a PRD
   fixes a defect.
2. **No prescribed workflow.** Specs as a runtime mode (Kiro), quest modes
   (Qoder) and scripted workflows (Claude Code, Agnes) are rejected. What was
   taken is the enforcement beside them: checks, sandboxes, hooks, snapshots.
3. **General over bespoke.** A parameter on `bash` rather than a Monitor tool;
   an index of rule files rather than a rule engine.
4. **Nothing starts executing after an upgrade.** Settings that were ignored
   before need a person's approval before they run code.

## Rejected

| Feature | From | Why |
| --- | --- | --- |
| Specs, quests, dynamic workflows, code mode | Kiro, Qoder, Claude Code, Codex, DeepSeek | prescribe a workflow or duplicate `bash` |
| Model-based approval review | Codex, Agnes, Claude Code | judgement quality unproven; revisit once 060 and 061 are in use |
| Repo wiki, embedding index, knowledge bases | Qoder, Kiro | the model can search with `bash`; the index goes stale |
| A budget shared by an agent tree | Codex | the owner's rule is that subagents run without limits |
| Forked subagents reusing the parent's transcript | DeepSeek | `docs/ARCHITECTURE.md`: a child never inherits the transcript |
| Built-in DeepSeek prices | DeepSeek | no model details are hardcoded in the binary |
| Refusing some commands even in bypass mode | Agnes | changes what bypass means; needs the owner's decision |
| Interactive terminals (PTY) for `bash` | Codex | deferred: worthwhile, but independent of this set. Designed in [071](071-interactive-terminals.md), which advises against building the tool yet |
| Automatic lessons from past sessions | Agnes | its own authors say the benefit is not shown |

## Update 2026-12-23

PRDs 055–069 are released. This update asks what to add next. It read the
changelogs again, added tools the first study left out (OpenCode, Qwen Code,
Gemini CLI, Amp, Cursor), and looked for everyday features the first study
passed over because it searched for powerful ones. Only documentation and
release notes were read; no product was run. "In OnlyBash" was checked in the
code of `dev` at `e650124`.

### What the tools shipped

The first study is a day old, so for its tools this lists recent releases,
including some it already covered.

| Tool | Newest read | Recent, and relevant here |
| --- | --- | --- |
| [Claude Code](https://raw.githubusercontent.com/anthropics/claude-code/main/CHANGELOG.md) | 2.1.357 (2.1.355–357 name only fixes) | 2.1.354 a notice when a conversation is open in two places; 2.1.352 deny and ask rules on one MCP parameter; 2.1.349 MCP event subscriptions (beta); 2.1.347 refuses to `rm` the home folder, the whole disk or a top-level system folder, and can ask about what auto mode blocked; 2.1.335 `Interrupt` hook |
| [Codex](https://github.com/openai/codex/releases) | rust-v0.180.0 | 0.180.0 automatic approval review by default in workspace-write, progress of long MCP calls; 0.179.0 a separate approval for a retry without the sandbox (we have PRD-061); 0.178.0 `/status` shows the month's spending and warns at 70 % and 85 % of the limit |
| [OpenCode](https://github.com/anomalyco/opencode/releases) | v2.6.7 | Markdown and JSON export, a screen-reader mode, opt-in search over sessions of all projects, clearer permission prompts, better [ACP](https://opencode.ai/docs/acp/) |
| [Kiro CLI](https://kiro.dev/changelog/cli/) | 3.13.0 | 3.12.0 sessions side by side, showing which needs attention; 3.10.3 refuses recursive deletes of the root or home folder; 3.10.0 `!` commands in a live terminal |
| [Qoder CLI](https://changelog.qoder.com/cli) | 1.2.3 | the permission dialog names the reason, the scope and the settings file; image placeholders in the prompt; `/export` asks before it overwrites |
| [Qwen Code](https://github.com/QwenLM/qwen-code/releases) | v0.31.0 | session search across workspaces; MCP events (experimental); 0.30.8 refreshes MCP tools when a server's list changes |
| [Gemini CLI](https://github.com/google-gemini/gemini-cli/releases) | v0.74.1 | only fixes seen in the notes of v0.70–v0.74 |
| [Amp](https://ampcode.com/news), [Cursor](https://cursor.com/changelog) | December 2026 | cloud machines, shared cloud agents, voice, a watch app |

### Candidates, checked against the code

| Candidate | Who has it | In OnlyBash |
| --- | --- | --- |
| Tell the person when a turn ends or a question waits | [Claude Code](https://code.claude.com/docs/en/terminal-config), [Codex](https://developers.openai.com/codex/config-reference) (`tui.notifications`) | **Missing.** `preferredNotifChannel` is accepted and ignored (`internal/config/claudecode.go:50`); nothing rings the bell or sends a notification |
| Images | [Claude Code](https://code.claude.com/docs/en/common-workflows), [Codex](https://developers.openai.com/codex/cli/features), Qoder, OpenCode | **Missing.** Message content is a string (`internal/model/model.go:19`); `read` refuses a PNG (`internal/runtime/tools_files.go:99`); an image from an MCP server becomes a line with its size (`internal/mcp/client.go:63`) |
| Keep "don't ask again" for the project | [Claude Code](https://code.claude.com/docs/en/permissions), Qoder | **Partly.** The answer lasts for the session (`internal/runtime/permissions.go:356`). A lasting rule has to be typed: `/permissions allow <rule>` |
| Ask about what auto mode blocked | Claude Code 2.1.347 | **Missing.** Auto mode refuses with a reason; the person runs the command or changes the mode (`internal/runtime/permissions.go:260`). A sandboxed command can already ask to leave the sandbox (PRD-061) |
| Spending over time | [Claude Code](https://code.claude.com/docs/en/costs) `/usage`, Codex `/status` | **Missing.** `/usage` shows this session only; each finished task's event has its `cost_usd` (`internal/server/executor.go:459`), and nothing adds them up |
| Find a conversation by what was said | Codex, OpenCode, Qwen Code, [Claude Code](https://code.claude.com/docs/en/sessions) (filter and preview) | **Partly.** The `--resume` picker matches the title, the ID and one prompt per conversation (`cmd/onlybash/cli_resume.go:126`); `/resume` takes a number, an ID or the exact title. Answers and other prompts are not searched |
| Editors drive the agent over ACP | [OpenCode](https://opencode.ai/docs/acp/), [Kiro](https://kiro.dev/docs/cli/acp/), [others](https://agentclientprotocol.com/get-started/agents) | **Missing.** The daemon has its own HTTP API |
| Refuse to delete the home folder or the disk, in every mode | Claude Code 2.1.347, Kiro 3.10.3 | **Missing** in bypass mode. In auto mode `rm -rf` counts as risky and is refused |
| MCP: tool list changes, events, questions from servers | Qwen Code, Claude Code | No code for questions from a server was found; list changes and events were not checked further |
| Export, diff, side question, recap, schedules, sandbox retry approval, file rewind | several | **Present** |

### Shortlist

Ranked by value to a person first, then by size and risk. None needs a new
dependency.

| # | Feature | Value to a person | Size | Risk | Fit with `AGENTS.md` |
| --- | --- | --- | --- | --- | --- |
| 1 | [072](072-tell-the-person-when-they-are-needed.md) Notifications | High: every long turn. People stop watching, and a waiting question stops the work | S | Low: a few bytes to the terminal; wrong terminals must stay silent | Terminal client only; the setting already exists |
| 2 | [073](073-images-the-model-can-see.md) Images the model can see | High: a screenshot of a broken page, a design, a chart, a test's screenshot | M | Medium: three wire formats, models without vision, tokens | No new tool: `read` learns it |
| 3 | [074](074-keep-an-approval-for-the-project.md) Keep an approval for the project | Medium: only modes that ask (manual, accept edits, ask rules) are affected, but there it repeats every session | S | Medium: a rule that is too wide lasts | Uses the rules and file that exist |
| 4 | Ask about what auto mode blocked | Medium to high: auto is the default mode | S | Medium: it brings prompts to a mode chosen to have none | Needs the owner's yes, so no PRD yet |
| 5 | Find a conversation by what was said, in `--resume` and `/resume` | Medium: grows with use | S to M | Low; reading many transcripts must stay fast | No index: scan the files ([077](077-find-a-conversation-by-what-was-said.md)) |
| 6 | Spending per day and project (`onlybash usage`) | Medium: only for people who pay per token | S to M | Low; models without a price must say "unknown" | Reads what is stored |

### Rejected, or left to the owner

| Feature | Why |
| --- | --- |
| Refusing some deletes even in bypass mode | Still changes what bypass means, so still **the owner's decision**. New since the first study: Claude Code and Kiro both do it now, for the home folder and the disk only |
| ACP | Real value for people who live in an editor, but a second protocol to maintain beside the HTTP API. Worth it when someone asks for it |
| Automatic approval review by a model | Now Codex's default. No evidence of its quality was found, and it costs a model call per approval |
| Review commands and reviewers (Qoder, Kiro) | A prescribed workflow; a skill does it |
| MCP events and MCP Apps | Beta or experimental where they exist |
| Side-by-side sessions, themes, vim keys | The agents hub shows which session needs input; the rest is taste, not work done |
| Screen-reader mode | Useful to the people who need it, but it needs testing with them first; plain output (`-p`) exists |
| Cloud machines, shared agents, voice, watch | Need a vendor's service |
| OpenTelemetry | A large dependency; the event stream has the data |
| Interactive terminals, folder trust, live output, long sessions, start-up time | Being worked on already |

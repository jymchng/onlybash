# PRD-054: What other coding harnesses do that OnlyBash does not

Status: study · Wave: — · Enables: 055–068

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

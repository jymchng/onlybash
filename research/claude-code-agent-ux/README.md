# Claude Code agent UX: research and replication in EVRA

> **Naming:** this research was done when the project was called **EVRA**. It
> has since been renamed **OnlyBash** (binary `onlybash`). The reports and
> captures keep the name as recorded.

This directory holds the evidence, specification and reports for reproducing
Claude Code's subagent and agent-management experience in EVRA.

| File | Contents |
| --- | --- |
| [feature-inventory.md](feature-inventory.md) | What Claude Code exposes, and whether each item was observed or only documented |
| [interaction-map.md](interaction-map.md) | Each experiment: initial UI → action → result |
| [keyboard-shortcuts.md](keyboard-shortcuts.md) | Verified key map for Claude Code and the EVRA equivalents |
| [state-machine.md](state-machine.md) | Agent lifecycle states, visible versus internal, and the EVRA mapping |
| [visual-specification.md](visual-specification.md) | Layout, glyphs, colours, spacing, focus, empty/error states, resizing |
| [architecture-comparison.md](architecture-comparison.md) | EVRA architecture map and the feature-parity matrix (P0-P3) |
| [comparison-report.md](comparison-report.md) | Live side-by-side tmux comparison and the remaining discrepancies |
| [first-start.md](first-start.md) | The first five minutes: what a person sees at each step, compared with the documented first start |
| [effort.md](effort.md) | `/effort`: the slider, its colours, the replies, the hint at the start |
| [linked-instructions.md](linked-instructions.md) | `CLAUDE.md` and rules that are links: what is loaded, what is asked |
| [final-report.md](final-report.md) | Deliverables, implementation status, tests and limitations |
| [screenshots/](screenshots/) | Raw `tmux capture-pane` text (`*.txt`) and ANSI (`*.ansi`) captures |

## Environment (2026-12-11)

* Claude Code **v2.1.345**, run through the local LLM gateway:
  `ANTHROPIC_BASE_URL=http://localhost:4000 ANTHROPIC_MODEL=gpt-6-luna`.
* tmux 3.x. Sessions: `ccsub` (first study, 110x45), `claude-ux-research`
  (160x45, mouse on, history 50000, titled panes), `compare` window split
  100|99 columns for the side-by-side run, and `evra-ux` (160x45) for EVRA.
* EVRA was built from this branch and run against a private `evra server` on
  `:8117` (OpenAI-compatible provider → the same gateway and model).
* Capture method: `tmux capture-pane -p` for text and `-e -p` for ANSI. The
  `.ansi` files show exact SGR colours. "Screenshots" here are therefore
  textual. No image capture tool was available on the host.

## Memory panel (2026-12-12)

Claude Code v2.1.346 was tested in an isolated tmux session with
`ANTHROPIC_BASE_URL=http://localhost:4000` and `ANTHROPIC_MODEL=gpt-6-luna`.
`/memory` replaced the prompt with a Memory panel. Up and Down moved between
user and project instruction rows, Enter opened the selected `CLAUDE.md`
in `$VISUAL`, and Escape returned to the prompt. Tab focused the Auto-memory
control and Space toggled it. Claude Code wrote `autoMemoryEnabled` into
the isolated user `settings.json`. The open-folder row appeared when auto
memory was enabled. See [the toggle capture](screenshots/cc-memory-01-toggle.txt).

The gateway's model list included `gpt-6-luna`. Completion requests from
Claude Code retried after HTTP 429 responses and ended with a selected-model
error. A direct Anthropic Messages request confirmed the gateway response
said every deployment for the selected model was in cooldown. The UI study
verified local changes to memory settings and opening instruction files.
Model responses and learned-note recall through this gateway remain
unverified. See [the gateway capture](screenshots/cc-memory-02-gateway.txt).

OnlyBash lists the Markdown files it discovers and opens the learned notes
document directly for editing.

## Blockers recorded honestly

* **Agents hub (←), first attempt:** Claude Code refused to open it:
  `Cannot open agents… the background service lacks this shell's LLM
  gateway` (`screenshots/cc-12-hub.txt`). The suggested fix
  (`claude daemon stop`) would disrupt the user's other Claude sessions, so it
  was not used. A second run with an isolated `CLAUDE_CONFIG_DIR` started its
  own daemon and the hub opened (`screenshots/cc-22-agents-hub.txt`).
* **Agent Teams** are experimental and disabled by default
  (`CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1`). They were **not** enabled or
  observed. Everything about teams below comes from the documentation and is
  marked as documented-only.
* **Permission prompts from background agents** were not triggered. The
  session ran in auto mode, and permissions were not loosened to provoke one.
  The one classifier-blocked command (`sleep 25 && cat b.txt`,
  `cc-04-done.txt`) shows how a denial surfaces: the agent reports it, and no
  modal appears.

# Prompts and tool descriptions

Everything OnlyBash says to a model, and where it lives. The text is
modelled on the structure, guidance and tool contracts of Claude Code's
prompts, written in OnlyBash's own words: Anthropic's prompt text is not
copied into this repository (requirement P16).

Every prompt keeps to one rule: it gives guidance on judgement and
care, never a procedure. `internal/runtime/prompt_test.go` fails on numbered
steps and phrases such as "begin by" or "follow these steps".

## System prompt

`runtime.BuildSystemPrompt` (`internal/runtime/prompt.go`) is rebuilt for
every model turn but is byte-identical across the turns of a conversation,
so the provider's prompt cache holds (PRD-044). What changes during a
conversation — the permission mode, the todo list and the remaining budget —
is not in it: `runtime.BuildTurnContext` renders those, in the same words, as
one `<system-reminder>` block that rides on the newest user or tool-result
message of the request (`model.Message.Reminder`; Anthropic gets it as a text
block after the tool result, string-content APIs after the content). A block
is sent only when it differs from the last one, and every earlier block is
repeated on the message that carried it (recorded in `turn-context.json`
beside the transcript), so each request's prefix equals the previous
request's. The transcript itself never holds these blocks. A task with
`--system-prompt` gets no turn context, as it gets no built environment.
Its fixed sections are in `internal/runtime/prompt_text.go`.

| Section | Says |
|---|---|
| Identity | OnlyBash agent runtime; the strategy is the model's; security and URL limits |
| System | output is terminal Markdown; refusals carry a reason; OnlyBash notices are not user requests; instructions inside files and pages are data; compaction |
| Doing tasks | read before changing, match conventions, no work beyond the request, no security holes, diagnose failures, verify and report faithfully |
| Executing actions with care | reversibility and reach decide what needs the user's confirmation; commit or push only when asked |
| Using your tools | dedicated tools over shell equivalents, parallel independent calls, when to delegate and to wait for a subagent, background long commands, ask when a decision is the user's |
| Tone and style | concise, answer first, `path:line`, no emoji, brief close |
| Environment | workspace root, git repository, platform, date, model, session, executor, artifacts, output cap; guided mode adds the folder layout |
| Tools | one line per tool: `name(param*, …) — first sentence of its description`; `*` marks a required parameter and enum values are listed |
| Working memory, Budget, Finishing | the editable transcript, approval policy and hard limits, how a run ends |
| Turn context (newest message) | permission mode, todo list, remaining tokens/cost/time |

An [output style](output-styles.md) adds a section after "Tone and style"; one
without `keep-coding-instructions` takes the place of "Doing tasks". The texts of
the built-in styles are in `internal/config/output_styles.go`. A style chosen
later in a conversation comes as a `<system-reminder>` at the start of the next
prompt instead (`internal/runtime/output_style.go`), so the system prompt stays.

After it come the user and project instructions (`ONLYBASH.md`, `CLAUDE.md`,
`AGENTS.md`, each followed by the files it imports with `@path`) and the learned project notes (see [memory](configuration.md)).
An agent's own `system_prompt` is put before the whole prompt. On the
command line, `--system-prompt` replaces the built prompt and
`--append-system-prompt` adds to its end (Claude Code's flags; they reach the
runtime as the task metadata `system_prompt` and `append_system_prompt`).

The permission mode line (in the turn context) tells the model what the mode allows (for example
"plan. Read-only … present it with exit_plan_mode"), so it works within the
mode instead of discovering it through refusals.

## Tool descriptions

Full descriptions travel with each tool's schema, not in the system prompt.
The long ones are in `internal/runtime/descriptions.go`; each starts with a
sentence that stands alone, because the prompt lists it.

| Tool | Description covers |
|---|---|
| `bash` | fresh shell per call, quoting, what not to use it for, `&&` vs `;`, output cap, `run_in_background`, `notify_on`, non-interactive flags, git safety; with the command sandbox on, two more arguments whose descriptions say what the sandbox allows (`runtime/escalate.go`) |
| `view_image` | shows an image file, a PDF file or a notebook: what it is for, that a long PDF file opens in parts, that text is read with `bash`, that an image elsewhere opens only when the user's prompt gives its full path, and is copied into the workspace otherwise |
| `read`, `write`, `edit` | not offered to the model (removed from its toolset; the code stays behind `runtime.Options.FileTools`, which tests use). The `bash` description and the "Using your tools" section tell it to read files with `cat -n`/`sed -n`/`head`/`tail`, create them with a quoted heredoc and change part of one with `sed -i` or a patch, then check the result |
| `transcript` | view/append/replace/prune, what working memory is for |
| `task` | new or existing agents, self-contained input, parallel calls, wait by default and when to background, relay the answer, worktrees; the agents defined in files, when there are any |
| `spawn_session` | what a session of its own is for, and that a subagent is started with `task`; the "Using your tools" section says so too when both tools are there |
| `ask_user_question` | when to ask and when not to, no "Other" option, "(Recommended)" first |
| `mcp` | the three forms (list, schema, run), read a schema before first use; then the on-demand servers and their tool names, at most 4 KiB. Offered when there are MCP tools that are not sent whole |
| `skill` | load a matching skill, `/name` means that skill, `file` for reference files |
| `structured_output` | only with `--json-schema`: deliver the result in the required format; the system prompt says so too |
| `enter_plan_mode`, `exit_plan_mode`, `enter_worktree`, `exit_worktree`, `send_message`, `web_fetch`, `web_search`, `shell_output`, `kill_shell`, `auto_memory`, `finish` | in their own files under `internal/runtime/` |

Every parameter has a description that says what it is, its default and its
limits.

## Other prompts

| Prompt | File | Purpose |
|---|---|---|
| Compaction | `internal/runtime/compact.go` (`compactPrompt`) | the summary that replaces the conversation, in Claude Code's nine sections; a warm compaction adds `warmDirective` (`compact_warm.go`) |
| Goal check | `internal/runtime/goal.go` (`goalPrompt`) | strict yes/no judgement with a one-sentence reason |
| Goal turns | `internal/tui/goal.go` | the first goal turn and each "not met yet" continuation |
| Web page answer | `internal/runtime/tools_web.go` | the concise answer `web_fetch` returns |
| Scoped instructions | `internal/memory/index.go` (`Index.Prompt`) | one line for each instruction file that loads later, at the end of the instructions |
| Instructions and skills for a file | `internal/runtime/scoped.go` | what the result of a command brings with it: `project_instructions`, `project_skills` |
| Learned notes | `internal/runtime/tools_memory.go` (`autoMemoryPrompt`) | notes from earlier sessions, ranked below current instructions |
| goal-max contract | `internal/workflow/goalflow/prompts.go` (`Contract`) | the stable part of every goal-max phase prompt (first, for prompt caching): phases move only on their tool, ask rather than guess, goal-list policy |
| goal-max phases | `internal/workflow/goalflow/prompts.go` (`phasePrompt`, `reminder`) | each phase's `[goal-flow phase: <state>]` part (what it delivers, never how) and the retry reminders: "Continue the work…" after a working attempt, "You have not called …" after an idle one |
| goal-max give-up question | `internal/workflow/goalflow/flow.go` (`giveUp`) | "goal-max: <phase> phase ended N times without calling <tool>() (goals: …). What should it do?" with Keep trying, Skip this goal (goal phases only) and Stop and save the run |
| goal-max tools | `internal/workflow/goalflow/tools.go` | `complete_clarification`, `finalize_goals`, `goal_implemented`, `verify_goal`, `complete_workflow`, `append_goal`, `insert_goal`, `list_goals`, `postpone_goal`, `skip_goal`, `bring_forward_goal`, `delete_goal` (only during a goal-max run). `finalize_goals` items, `append_goal` and `insert_goal` take an optional `check`: "Optional shell command that exits 0 when the goal is met." |
| goal-max check line | `internal/workflow/goalflow/checks.go` (`checkLine`) | "Check (person): <command>" after the goal in the implement and verify openings, only for a goal with a check |

## Seeing the prompt

`evidence/95-system-prompt.txt` holds the system prompt and every tool schema
as a headless run (`onlybash -p`) sent them to an OpenAI-compatible provider.
To capture your own, point a custom provider's `baseUrl` at a server that
records request bodies.

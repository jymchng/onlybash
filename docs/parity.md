# Parity with Claude Code

What Claude Code documents, and what OnlyBash does. This is the one table to keep
up to date: a change that closes a gap changes its row in the same pull request.

- Checked on 24 December 2026 at commit `bb8273e7` and again on 25 December on `dev`
  after v0.8.177, in the source and with the built program against a stand-in
  model. On 26 December, after v0.8.195, every name under "missing" was looked for
  again in the source, and the keys, the screen and twenty common moments were walked
  again in tmux ([evidence](../evidence/card-448/README.md)). On 28 December the pages about
  hooks, MCP, skills, subagents, memory, settings, environment variables, models, costs, tools, the status line and
  `-p` were read from beginning to end beside the source; of the reference of the settings only the
  entries of the keys that OnlyBash reads. On the same day
  every row under "same" without a test beside it was tried in the built program or
  given its test ([evidence](../evidence/card-477-parity/README.md)); the wrong ones were
  repaired or corrected. On 29 December the changelog was read again from 2.1.341 on, every name of a
  setting, flag, command, tool, hook and key in the documentation was looked for in this table, and forty rows under
  "same" were tried once more, where the program had changed most ([evidence](../evidence/card-518/README.md)). On 31 December the
  changelog had nothing newer. The corrections in 2.1.341 to 2.1.353 were gone through one by one, most of them only read, the changed
  pages were compared, and twenty-four rows were tried beside Claude Code 2.1.355 ([evidence](../evidence/card-538/README.md)).
- Claude Code: its public documentation and changelog up to 2.1.358, the newest version in it on 31 December 2026
  (<https://code.claude.com/docs>); since 30 December also the screen of the installed program, nothing else.

| Status | Meaning |
| --- | --- |
| same | no difference found to what the documentation says |
| partly | there, with the difference named |
| missing | OnlyBash has nothing for it |
| on purpose | different by a decision, which is named |
| not for OnlyBash | belongs to Anthropic's own services or models, or is removed in Claude Code |

**Decisions** that stand above Claude Code: the model has no Read, Edit or Write
tool and works with `bash` (**P58**); the command sandbox is off and file snapshots
are on by default (**defaults**); settings committed in a repository count only where
they restrict, and the rest is ignored with a warning (**repository**); MCP servers
started with `npx` or `uvx` without a version are only warned about (**npx**). Hooks run only after you
approved them (**approval**, [Hooks](configuration.md#hooks)).

**Proof.** A file, a test, or a section of these documents. *run* means that the
built program was started and gave that answer. Everything else was read, not run;
the tests named here run in CI. For a missing name the proof is that the place where
such names are defined does not have it: slash commands `internal/tui/slash.go`, flags
`cmd/onlybash/cli_chat.go`, tools `internal/runtime/tools*.go`, settings
`cmd/onlybash/testdata/inventory.golden` and `internal/config/claudecode.go`, hook
events `internal/hooks/config.go`, environment variables `internal/envvar/registry.go`.
Cards and names such as P19 are explained under
[Gaps in order of use](#gaps-in-order-of-use).

## Slash commands

| Command | Status | Difference, and proof |
| --- | --- | --- |
| `/add-dir` | partly | without a folder it says how to use it, where Claude Code asks for one in a dialog; `internal/tui/extra_cmds.go` (`internal/tui/turn_cmds_test.go`) |
| `/agents` | not for OnlyBash | removed in Claude Code, which prints a reminder; the hub is `←` or `onlybash agents` |
| `←`, then Enter on a session | same | the terminal goes over to it, with its folder, mode and flags; what you left goes on, `Esc` in the hub returns ([Opening another session](tui.md#opening-another-session), `test/e2e/switch_test.go`, `test/e2e/opened_session_test.go`). `/tasks` opens a copy made with `/fork` too, where Claude Code does nothing at Enter |
| `/autocompact` | partly | takes `on` and `off` as well; `auto` stands for 400,000 tokens for every model, or the model's window if that is smaller; it starts 33,000 before, at 367,000 and 967,000 as in Claude Code; saved for the model in use, as there ([Slash commands](tui.md#slash-commands)) |
| `/background`, `/bg` | same | with a prompt too (`internal/tui/session_stop.go`, `internal/tui/small_cmds_test.go`, `internal/tui/session_cmds_test.go`) |
| `/batch` | yes | [as in Claude Code](skills-and-mcp.md#batch); no agent starts before the answer Start, whatever the mode |
| `/branch` | same | `internal/tui/side_cmds.go`; `/subtask` works in it before its first prompt ([`/fork` and `/subtask`](tui.md#fork-and-subtask)) (`internal/server/title_test.go`) |
| `/btw` | same | its sheet and keys too ([Side questions](tui.md#side-questions), `internal/tui/side_panel.go`); from a subagent's view it asks about the main conversation (`internal/tui/side_panel_test.go`) |
| `/bug`, `/feedback` | not for OnlyBash | they send a report to Anthropic. OnlyBash sends none; [`/debug`](tui.md#slash-commands) looks into a problem, and one to report goes to the issues on GitHub |
| `/cd` | partly | the client starts again in the folder, on the same conversation (`cmd/onlybash/cli_cd.go`); Tab completes folders (`internal/tui/small_gaps_test.go`); `CwdChanged` hooks run with the next prompt |
| `/changelog`, `/release-notes` | same | `internal/tui/changelog_panel.go` (`internal/tui/changelog_panel_test.go`) |
| `/clear`, `/reset`, `/new` | same | with a name for the one before ([Starting a new conversation](tui.md#starting-a-new-conversation)) (`internal/tui/clear_cmd_test.go`) |
| `/code-review`, `/review` | partly | levels, which also change the instructions (`internal/runtime/review_depth_test.go`), `--fix`, `--comment`, `--max-findings`, pull requests, branches, commits and paths; `--include-nits`, `--include-pre-existing`, `--stack`, [`REVIEW.md`](skills-and-mcp.md#reviewmd) without its `@` lines; no `ultra` or GitLab; it runs in the conversation, and the model cannot start it ([Bundled](skills-and-mcp.md#bundled-code-review-and-security-review)) |
| `/color` | same | `internal/tui/extra_cmds_test.go` |
| `/compact` | same | with instructions, also with `-p` (`internal/runtime/compact_typed_test.go`) |
| `/config`, `/settings` | partly | rows to switch and search (`internal/tui/config_panel.go`), and `key=value` for every setting, in the user's file; with `-p` for those of looks and answers (`internal/tui/print_command_test.go`), Claude Code refuses only what its panel asks about |
| `/context` | same | `internal/tui/context_advice_test.go` |
| `/copy` | same | the Nth reply, one code block or quote, `w` for a file, `copyFullResponse` (`internal/tui/copy_picker.go`, `internal/tui/turn_cmds_test.go`) |
| `/dataviz` | not for OnlyBash | a text of Anthropic's that comes with Claude Code (P19); a skill of your own does the same |
| `/deep-research` | same | a [workflow](workflows.md) of our own making; `internal/workflow/script/deep_research_test.go` |
| `/debug` | same | the prompt has the end of the logs, with keys and headers hidden, instead of the file's name (`internal/tui/debug_cmd.go`, `internal/tui/small_cmds_test.go`) |
| `/diff` | same | the panel beside the conversation from 110 columns, else the dialog: files with counts, one turn, three comparison bases, repositories, `ask`. A turn also shows what its commands changed ([The changes](tui.md#the-changes-diff), `internal/tui/diff_side_test.go`) |
| `/doctor` | yes | `/doctor` checks without a model; `/doctor fix` has the agent repair, with a question for each change; `/doctor prompt-audit [path]` as in Claude Code, and it asks which edits to make. No alias `/checkup` |
| `/effort` | same | looks as there ([what was seen](../research/claude-code-agent-ux/effort.md)), but its colours stand still; beyond it `Custom…`, for a level of the provider's own; saves for the model in use; `status`, `auto` and `ultracode` too; ultracode works with every model and lifts the [limit of subagents at once](agents.md#how-many-at-once) (`internal/tui/effort.go`, `internal/tui/switch_cost_test.go`, `internal/tui/ultracode_test.go`, `internal/tui/effort_look_test.go`) |
| `/exit`, `/quit` | same | asks only for what really stops: a turn, shells and subagents go on in the daemon ([Leaving](tui.md#leaving-a-conversation), `internal/tui/leave.go`, `internal/tui/leave_test.go`) |
| `/export` | same | also Markdown and `--all`; names what was cut (`internal/export/left_out_test.go`); keeps a file that exists ([Exporting](tui.md#exporting-a-conversation)) (`internal/tui/export_panel_test.go`) |
| `/fast` | not for OnlyBash | a mode of Anthropic's models |
| `/fewer-permission-prompts` | partly | rules for exactly what ran, in `settings.local.json`, because a repository's own rules allow nothing here ([Bundled](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings)) |
| `/fork` | partly | the copy makes a worktree of its own before it changes files, from the current commit unless `baseRef` is set; it commits there, but does not push unasked; the name in the confirmation cannot be clicked ([`/fork` and `/subtask`](tui.md#fork-and-subtask)) |
| `/goal` | same | [Working with a goal](tui.md#working-with-a-goal): 8,000 characters, it goes on in a session in the background without a terminal (`internal/server/goals_test.go`), and a goal that its own limit ended is told from one that is met; with `-p` too, as one run ([Without the terminal](tui.md#without-the-terminal), `cmd/onlybash/print_goal_test.go`); `/goal-max` is OnlyBash's own (`internal/tui/goal_shared_test.go`) |
| `/help` | same | (run) |
| `/hooks` | partly | also approves; shows what does not run as unsupported (run) |
| `/ide` | not for OnlyBash | it speaks to Claude Code's own extension in the editor (P23) |
| `/import` | same | also Claude Code's own settings and Cursor's rules. Imported servers stay off until you turn them on; what would replace something is asked about by itself ([Importing](skills-and-mcp.md#importing-from-claude-code-codex-gemini-cli-and-cursor), `internal/importing/importing_test.go`, `internal/importing/claude_test.go`) |
| `/init` | partly | writes `AGENTS.md`, not `CLAUDE.md`; no interactive form; names `/import` when Claude Code, Codex or Gemini CLI has something new (`internal/tui/init_import_test.go`) |
| `/insights` | partly | asks before anything is sent, and reads up to 200 conversations of the last 30 days, prompts and counts only; each run reads them again. No estimate for auto mode. How the report looks is our own ([`/insights`](skills-and-mcp.md#insights-and-team-onboarding), `internal/runtime/insights_test.go`) |
| `/keybindings` | same | [Keybindings](tui.md#keybindings) (`internal/tui/keybindings_test.go`) |
| `/list-agents`, `/peers` | same | conversations that ended are listed too, since the daemon can go on with them; `internal/tui/list_agents.go` (`internal/tui/small_cmds_test.go`) |
| `/login`, `/logout` | partly | for the OnlyBash account ([account.md](account.md)); a model provider is `onlybash auth login` in a shell. `/logout` does not leave the program |
| `/loop`, `/proactive` | partly | with an interval, at the model's own pace, or without a prompt (`loop.md` or the built-in one); not with `-p`, which says so. `/schedule add` is for prompts that run in a new session |
| `/mcp` | same | `enable` does not approve a project's server: `/mcp approve` does (`internal/tui/mcp_panel_test.go`) |
| `/memory` | same | also shows imports, sizes and what was left out (`internal/tui/memory_test.go`) |
| `/model` | partly | saves for new sessions, `Tab` or `Ctrl+S` for this one, as letters filter the list; `←`/`→` choose the effort (`internal/tui/picker_effort.go`) |
| `/notifications` | same | no login of an account expires here; also what the line above the prompt said in passing ([Slash commands](tui.md#slash-commands), `internal/tui/restart_cmd_test.go`) |
| `/output-style` | same | [output-styles.md](output-styles.md) (`internal/tui/output_style_test.go`) |
| `/permissions`, `/allowed-tools` | same | the tabs Recently blocked, Allow, Ask, Deny, Workspace and Auto mode; a blocked command, also one of a subagent that has ended, can be allowed once or get a rule (`internal/tui/auto_rules_tab_test.go`, [PRD-076](prds/076-allow-what-auto-mode-blocked.md)) |
| `/plan` | partly | mode, description and view; the plan stands [beside the conversation](tui.md#the-plan-beside-the-conversation) from 110 columns, else on the whole screen, with comments on lines that go as one answer, and `/plan open` carries the last one out after a choice of the mode (`internal/tui/plan_panel_test.go`, `plan_open_test.go`). There the permission mode stays while the agent plans (`internal/runtime/plan_beside_test.go`). Missing: a setting that has `/plan` turn on plan mode there too; `Shift+Tab` still reaches plan mode in every window, which it skips in Claude Code |
| `/plugin` | partly | list, install, configure, enable, disable, uninstall; what is not supported is under [Plugins](#plugins) |
| `/recap` | same | on demand, and by itself after an absence while the prompt cache is warm ([Recap](tui.md#recap), `internal/tui/aside_test.go`) |
| `/rate-limit-options` | same | wait here, do not wait, or another model; credits and plans are the provider's ([When a rate limit stops the turn](tui.md#when-a-rate-limit-stops-the-turn), `internal/tui/local_menu_test.go`) |
| `/reload-plugins` | same | changes count from the next prompt, so there is no `--force` (`internal/tui/plugin_panel_test.go`) |
| `/reload-skills` | same | counts your own and the project's skills, not the bundled ones (`internal/tui/extra_cmds_test.go`) |
| `/rename` | same | without a name it is made from the first prompt, not by a model (`internal/tui/session_cmds_test.go`) |
| `/restart`, `/update` | same | for everyone, and on every system; `/restart-daemon` is something else ([Updating](configuration.md#updating)) (`internal/tui/restart_cmd_test.go`, `cmd/onlybash/restart_program_test.go`) |
| `/resume`, `/continue` | partly | the picker with all its keys: preview, name, all projects, worktrees, branch, archive ([The keys of the picker](tui.md#the-keys-of-the-picker), `internal/tui/resume_look_test.go`). A name is looked up in all worktrees of the repository (`internal/tui/resume_names_test.go`); `/resume NAME` opens the list when two have it, where Claude Code reports an error. Conversations that added this folder with `/add-dir` are not listed; those of `-p` are |
| `/rewind`, `/undo`, `/checkpoint` | partly | the permission mode always stays; in Claude Code a prompt that was sent in plan mode turns that on again; conversation, files or both, also what `bash` changed; summarize from or up to a prompt; it also goes back before a summary (`internal/runtime/whole_test.go`); the prompts in a list to choose from, and `/rewind n` goes to the menu for one at once (`internal/tui/rewind_list.go`, `rewind_menu.go`) |
| `/run`, `/verify` | same | [Bundled](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings); the model cannot start them (`internal/runtime/bundled_test.go`) |
| `/run-skill-generator` | same | [Bundled](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings); it writes the skill and leaves the commit to you (`internal/runtime/bundled_test.go`) |
| `/sandbox` | partly | the three modes, kept for the project but in your own folder, and only stricter than the settings (`internal/config/sandbox_choice.go`); a missing sandbox is named in the panel, not on a Dependencies tab; no Overrides and Config tabs |
| `/schedule` | on purpose | prompts on this machine, not in Anthropic's cloud (PRD-063) |
| `/security-review` | same | `internal/runtime/review_test.go` |
| `/simplify` | same | [Bundled](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings) (`internal/runtime/bundled_test.go`) |
| `/skill-doctor` | partly | on the Stats tab of `/plugin`, as text with `-p`; plugins without a skill used in the last 30 days are named, but not those that have only hooks or servers ([Finding unused skills](skills-and-mcp.md#finding-unused-skills), `internal/server/skill_uses_test.go`) |
| `/skills` | same | search, sort, switch; the bundled skills are a group at the end, closed at first (`internal/tui/skills_panel_test.go`) |
| `/stats` | same | the Stats page of `/usage`: a map of active days, streaks, the most active day, the favourite model, tokens by model (`internal/tui/activity.go`); periods with the keys of `/usage` |
| `/status` | same | also the retries, the fallback models and the budget of conversations, which Claude Code does not show (`internal/tui/policy_rows_test.go`) |
| `/statusline` | same | in words, or a command (`internal/tui/context_advice_test.go`) |
| `/stop` | same | also in a session that is not in the background, and as a reply in the hub (`internal/tui/session_stop.go`, `internal/tui/hub_stop_test.go`) |
| `/subtask` | same | [`/fork` and `/subtask`](tui.md#fork-and-subtask) (`internal/server/fork_test.go`) |
| `/ship`, `/steward` | partly | on GitHub with `gh`; the model makes the commit, the push and the pull request itself, so each asks or runs as your rules say, and there is no countdown before them. Not on GitLab, Bitbucket or Azure DevOps ([`/ship`](skills-and-mcp.md#bundled-ship-and-steward); `internal/runtime/ship_test.go`, `internal/server/ship_test.go`) |
| `/tasks`, `/bashes` | same | names a subagent's model; also the goal and the copies made with `/fork`; asks before it removes a reminder or stops either of these ([`/tasks`](tui.md#tasks); `internal/tui/bgtasks_test.go`) |
| `/team-onboarding` | partly | asks before anything is sent; goes by this project's conversations only, since the guide is for others; the parts of the guide are our own, written to `ONBOARDING.md`. No link to share, which is a service of claude.ai ([`/team-onboarding`](skills-and-mcp.md#insights-and-team-onboarding), `internal/runtime/insights_test.go`) |
| `/terminal-setup` | partly | the binding for Shift+Enter in VS Code, Cursor, Devin Desktop, Alacritty and Zed; does not change `gpuAcceleration` or the wheel of the editor, and says for Apple's Terminal and iTerm2 what to turn on instead of doing it ([Shift+Enter](tui.md#shiftenter), `internal/termsetup/termsetup_test.go`) |
| `/focus` | same | [The focus view](tui.md#the-focus-view), `internal/tui/focus_test.go`; the lines are counted from the file snapshots |
| `/theme` | partly | [Themes](tui.md#themes): `auto`, files, a new one or a change with a live preview (`internal/tui/theme_editor_test.go`), a changed file counts at once; 15 of the tokens, the others colour what is not here or are ignored; the list shows the marked one, `Ctrl+T` switches the colours of code; two themes with high contrast are ours |
| `/tui` | on purpose | it chooses between two renderers; OnlyBash always uses the whole screen, and plain lines with `axScreenReader` |
| `/scroll-speed` | same | the slider, tried with the wheel while it is open, or a number after the command ([tui.md](tui.md#scroll-speed), `internal/tui/scroll_speed_test.go`); the number is lines a notch |
| `/update-config` | same | [Bundled](skills-and-mcp.md#bundled-simplify-verify-run-and-the-settings) (`internal/runtime/bundled_test.go`) |
| `/usage`, `/cost` | same | with spending per day, project, model of each provider, and conversation; the line about the cache names no cause of a miss (`internal/tui/cache_count_test.go`). Claude Code's plan limits, shares per skill or MCP server, and recommendations are missing |
| `/voice` | not for OnlyBash | it needs a claude.ai account: Anthropic's service turns speech into text |
| `/workflows` | partly | watch, stop, pause, resume, restart an agent, filter, save ([workflows.md](workflows.md)); an agent's detail has its latest calls and its list (`internal/tui/workflow_calls_test.go`); an agent that falls silent does not begin again by itself; P22 |
| `/access`, `/advisor`, `/artifact…` (also `/artifact-capabilities`, `/artifact-diagramming`), `/artifacts`, `/auto-mode-setup`, `/autofix-pr`, `/big-bets`, `/buddy`, `/chrome`, `/claude-api`, `/claude-approvals`, `/claude-in-chrome`, `/design…`, `/desktop`, `/eval-builder`, `/install-github-app`, `/install-slack-app`, `/mobile`, `/motion`, `/passes`, `/plugin-authoring`, `/powerup`, `/privacy-settings`, `/project`, `/radio`, `/rate-limit-options`, `/remote-control`, `/remote-env`, `/setup-bedrock`, `/setup-vertex`, `/slides`, `/stickers`, `/tags`, `/teleport`, `/ultrareview`, `/upgrade`, `/usage-credits`, `/web-setup`, `/whiteboard` | not for OnlyBash | Anthropic's account, cloud, apps and guides |
| `/workflow-authoring` | on purpose | the model gets the script reference with the tool `workflow` ([workflows.md](workflows.md)) |
| `/heapdump`, `/pr-comments`, `/ultraplan`, `/vim` | not for OnlyBash | no JavaScript heap; removed. Vim keys: `/config` |

A command inside a prompt (`hi /st`) completes as in Claude Code, and a command of
your own replaces a built-in one of the same name ([Skills](skills-and-mcp.md#skills)).

## Flags

An unknown flag ends with a message that names it and the nearest one there is (run).

| Flag | Status | Difference, and proof |
| --- | --- | --- |
| `onlybash "prompt"`, `-p`, piped text, `-c`, `-r` | same | `-r ID` also from another folder (run) |
| `--add-dir`, `--append-system-prompt`, `--system-prompt`, `--fork-session`, `--name`, `--session-id`, `--no-session-persistence` | same | `--session-id` not with `--name`, `--bg` or `--fork-session` (`cmd/onlybash/cli_goalflow_test.go`, the others run) |
| `--agent` | partly | an agent file or built-in agent, also an agent of the server; its limits bind its subagents; not used with `--resume`, which keeps the conversation's; not for sessions started from `onlybash agents` ([evidence](../evidence/card-p48/README.md)) |
| `--agents` | partly | fields without effect in [agent files](agents.md#fields) have none here; also checked with `--resume` |
| `--append-system-prompt-file`, `--system-prompt-file` | same | `cmd/onlybash/prompt_files_test.go` |
| `--append-subagent-system-prompt`, `--append-subagent-system-prompt-file` | same | `internal/server/run_flags_test.go` |
| `--exclude-dynamic-system-prompt-sections` | same | the instruction files move too (`internal/runtime/moved_sections.go`) |
| `--system-prompt-snapshot` | missing | OnlyBash builds the system prompt anew for every turn, as Claude Code with `off` |
| `--allowedTools`, `--disallowedTools` | same | a `deny` or `ask` rule that can match nothing is named (`TestCLIDeadRules`), an `allow` rule is not, as there (run) |
| `--allow-dangerously-skip-permissions`, `--dangerously-skip-permissions`, `--permission-mode` | same | an unknown mode is refused (run) |
| `--autocompact` | partly | the managed settings go before it; `auto` is 400,000 tokens, or the model's window if that is smaller; less than 100,000 is accepted |
| `--ax-screen-reader` | same | [Screen reader mode](tui.md#screen-reader-mode) (`internal/tui/screen_reader_test.go`) |
| `--bare` | same | `internal/server/restrictions_test.go` and run |
| `--betas` | same | goes to Anthropic-style APIs only (`internal/model/betas_test.go`) |
| `--bg`, `--background` | partly | without `--exec`: a background job here is a conversation, and there is no view of a command without one |
| `--debug`, `--debug-file` | same | (run) |
| `--disable-slash-commands` | same | `internal/runtime/loop_test.go` |
| `--effort` | same | `ultracode` too; beyond Claude Code it takes [a word of the provider's own](configuration.md#a-level-of-your-own), so a slip gets a question and not a refusal (`internal/model/effort_level_test.go`) |
| `--fallback-model` | same | [When the model is not available](configuration.md#when-the-model-is-not-available-fallbackmodel) (`internal/server/fallback_test.go`) |
| `--forward-subagent-text` | partly | no thinking blocks; without the flag the task and the tool calls, as there (`internal/tui/print_forward_test.go`) |
| `--include-hook-events` | partly | no `hook_progress`; hooks of subagents are not in it; `Notification` and `SessionEnd`, which have no `hook_started` in Claude Code either, are missing altogether (`internal/server/run_flags_test.go`) |
| `--prompt-suggestions` | same | `internal/tui/aside_test.go`; in the terminal suggestions are off until you turn them on ([Suggested next prompt](tui.md#suggested-next-prompt)) |
| `--from-pr` | same | [Pull requests](tui.md#pull-requests); a push is looked up once, not again after later commands (`cmd/onlybash/resume_scale_test.go`) |
| `--ide` | not for OnlyBash | see `/ide`; P23 |
| `--init`, `--init-only`, `--maintenance` | same | `--init-only` needs a provider that is set up (`evidence/card-p18`, `internal/server/run_flags_test.go`) |
| `--include-partial-messages`, `--input-format`, `--output-format`, `--replay-user-messages`, `--verbose` | same | `internal/tui/print_json_test.go`; the fields differ, see [Input and output of -p](#input-and-output-of--p) |
| `--json-schema` | same | `internal/runtime/loop_test.go` and run |
| `--max-budget-usd` | partly | subagents and all messages of a run count and end at once, as there (`internal/server/budget_shared_test.go`), one request beyond the limit at most (`internal/runtime/budget_gate_internal_test.go`), the agents of a workflow at their next reply; works with a known price, without one a warning says that it cannot (run) |
| `--max-turns` | same | `internal/runtime/loop_test.go` and run |
| `--mcp-config`, `--strict-mcp-config` | same | `internal/server/worktree_test.go` and run |
| `--model` | partly | any provider's model; one that `availableModels` leaves out is replaced and that is said (run); the aliases, but not `[1m]` behind them ([Short names](configuration.md#short-names-opus-best-opusplan)) |
| `--permission-prompt-tool` | same | `internal/runtime/permissions_test.go` |
| `--permission-prompts` | partly | `none` (`internal/server/run_flags_test.go`); `host`, given with stream-json input, asks the program that runs OnlyBash. Without the flag nobody is asked, as a program that does not know of the questions would leave them open; an answer cannot change the input or save a rule, and after 10 minutes without one the call is refused ([Questions to the program](reference.md#questions-to-the-program-and-interrupts), `cmd/onlybash/driven_host_test.go`) |
| `interrupt` of the Agent SDK | partly | a `control_request` line, whose form is OnlyBash's own because the public documents do not show it; the other requests (model, permission mode) are answered with an error: `/model` works as a message (`cmd/onlybash/driven_host_test.go`) |
| `--plugin-dir` | same | a folder, a `.zip` or a folder of plugins ([Plugins](plugins.md#from-a-folder), `internal/plugins/session_dir_test.go`); its hooks, monitors and programs do not run, as nobody approved them |
| `--plugin-url` | same | an archive is used only after you have seen what is in it and said yes, or with its digest in the address: this is our own ([Plugins](plugins.md#from-an-address), `internal/plugins/url_test.go`); its hooks, monitors and programs do not run |
| `--restricted` | same | `Read` also lists a folder, as there is no other way to; web search too needs its name in `--tools`, project instruction files are not read, and `--plugin-dir` does not go with it: these are our own ([Restricted conversations](configuration.md#restricted-conversations), `internal/server/restricted_test.go`) |
| `--channels` | partly | see [MCP](#mcp) |
| `--safe-mode` | same | `internal/server/run_flags_test.go`, `evidence/card-p18` |
| `--setting-sources` | same | an unknown word is refused (run) |
| `--settings` | partly | every key that can count for one conversation; what the daemon shares (`providers`, `enabledPlugins` and others) is refused by name (run); `env` cannot change what OnlyBash reads itself (`evidence/card-408`) |
| `--teammate-mode`, `--tmux` | missing | teammates are always in the terminal you have, which is the default there too (`in-process`); `--tmux` run |
| `--tools` | partly | `Read` stands for looking at pictures (**P58**); a name that is no tool is said on stderr |
| `--version` | same | run |
| `--worktree` | partly | in `.onlybash/worktrees`; one that is there is opened as it is, never reset; the worktree of a pull request (`"#123"`) has a trust of its own and gets no copies of `.worktreeinclude` (`cmd/onlybash/cli_worktree_pr_test.go`) |
| `--advisor`, `--allow-account-switch`, `--chrome`, `--cloud`, `--correlation-id`, `--desktop`, `--environment`, `--metadata`, `--no-chrome`, `--ref`, `--remote…`, `--teleport` | not for OnlyBash | Anthropic's account, cloud and apps |
| `--enable-auto-mode` | not for OnlyBash | removed in Claude Code; `--permission-mode auto` |

## Subcommands

A word that is no subcommand is a prompt: `onlybash install` asks the model (run). One
close to a known command is questioned first ([CLI](reference.md#cli)).

| Subcommand | Status | Difference, and proof |
| --- | --- | --- |
| `agents`, `agents --json` | same | run |
| `attach`, `logs`, `rm` | same | `logs` without a name shows the daemon's log (run) |
| `auth login`, `logout`, `status` | partly | for any provider; `status` has the fields `loggedIn`, `authMethod` and `configDirectory` and the exit code as there, without those of a claude.ai account (`cmd/onlybash/auth_status_test.go`) |
| `auto-mode` | same | `defaults`, `config`, `critique` and `reset`; the built-in rules are in our own words, and a command of the agent cannot reset (`cmd/onlybash/cli_auto_mode_test.go`, [Auto mode](configuration.md#auto-mode)) |
| `daemon` | partly | `status`, `stop` and `logs` (`cmd/onlybash/cli_complete_test.go`); no `run` in the foreground, nor `stop --keep-workers`: a stopped daemon ends its sessions' turns, and `onlybash respawn` goes on with one; also `onlybash restart` |
| `doctor` | partly | see `/doctor` |
| `gateway`, `remote-control`, `self-hosted-…`, `ultrareview` | not for OnlyBash | Anthropic's services. To read and answer from a phone without one: [`onlybash web`](web.md) |
| `import` | same | see `/import` (`cmd/onlybash/cli_import_test.go`) |
| `install` | on purpose | `onlybash update`, and the install script for a version you name (`ONLYBASH_VERSION`, [Updating](configuration.md#updating)) |
| `mcp add`, `add-json`, `get`, `list`, `remove`, `login`, `logout` | same | also `approve` (`cmd/onlybash/cli_mcp_test.go`); a name that is there already is refused, one in several scopes needs `-s` (`cmd/onlybash/cli_mcp_twice_test.go`) |
| `mcp add-from-claude-desktop` | same | numbers instead of a dialog; also on Windows, or with a file you name ([Importing](skills-and-mcp.md#importing-servers-from-claude-desktop), `cmd/onlybash/cli_mcp_import_test.go`) |
| `mcp serve` | on purpose | one tool, `bash`, as the model has no other for files; no commands in the background ([OnlyBash as a server](skills-and-mcp.md#onlybash-as-an-mcp-server), `internal/server/mcp_skills_test.go`) |
| `plugin …` | partly | also `validate` (run); see [Plugins](#plugins) |
| `purge` | same | `onlybash purge [PATH]`, with `--dry-run`, `--yes`, `--interactive` and `--all`; the list to pick a project from takes a number (`cmd/onlybash/cli_purge_test.go`, `internal/server/purge_test.go`); see [Deleting what is kept about a project](configuration.md#deleting-what-is-kept-about-a-project) |
| `respawn` | same | sessions run in the daemon: a new binary needs `onlybash restart` first (`cmd/onlybash/cli_respawn_test.go`) |
| `setup-token` | same | for the OnlyBash account ([Scripts and CI](account.md#scripts-and-ci)) (`cmd/onlybash/cli_login_test.go`) |
| `stop` | partly | without an id it stops the daemon |
| `update` | same | `internal/update/update_test.go` |

## Tools

| Tool | Status | Difference, and proof |
| --- | --- | --- |
| `Bash` | same | tool `bash`; background shells with `run_in_background`; a command at its timeout goes on in the background, with a time limit where nobody attends the run (`internal/runtime/loop_test.go`, `internal/shell/long_test.go`) |
| `Read`, `Edit`, `Write`, `Glob`, `Grep`, `NotebookEdit` | on purpose | the model uses `bash` (**P58**). `view_image` opens pictures, PDF files and notebooks. A picture that is too large is made smaller, but for GIF and WebP; notebooks are changed with `bash` |
| `Agent` | partly | tool `task`; always in the background, the answer comes as a notification |
| `AskUserQuestion` | same | tool `ask_user_question` (`internal/server/ask_test.go`) |
| `CronCreate`, `CronDelete`, `CronList`, `ScheduleWakeup` | on purpose | one tool, `reminder`, which takes intervals, times and days instead of cron lines; rules and agent files take the names of Claude Code |
| `EnterPlanMode` | same | tool `enter_plan_mode`; the main agent only (`internal/runtime/permissions_test.go`) |
| `Ctrl+G` at a plan, `showClearContextOnPlanAccept` | same | [Elements](tui.md#elements), `internal/tui/plan_question.go`; the context is cleared by a new conversation, and the old one is kept (`internal/tui/plan_question_test.go`) |
| `ExitPlanMode` | partly | tool `exit_plan_mode`; "use auto mode" is offered when the model came from auto mode, else accepting edits |
| `EnterWorktree`, `ExitWorktree` | partly | tools `enter_worktree`, `exit_worktree`; a question before work is lost, also when you quit; `/clear` and `/branch` leave the worktree ([Worktrees](reference.md#worktrees), `internal/server/session_worktree_test.go`) |
| `ListAgents`, `SendMessage` | partly | `send_message` and `session_status` |
| `ListMcpResourcesTool`, `ReadMcpResourceTool` | same | one tool, `mcp_resources` ([Resources and prompts](skills-and-mcp.md#resources-and-prompts)) (`internal/server/mcp_offers_test.go`) |
| `McpEvents`, `ReadNotifications` | missing | not built, see [MCP](#mcp) |
| `WaitForMcpServers` | on purpose | nothing has to be called: a prompt waits up to 5 seconds (`MCP_CONNECT_TIMEOUT_MS`) for a server that is still starting, and one that comes later joins the turn that runs (`Soon` in `internal/mcp/patience.go`, `internal/mcp/patience_test.go`) |
| `LSP` | partly | the lookups and the errors after a change, with a plugin's server; errors that were there before are told once too ([Language servers](plugins.md#language-servers); `internal/lsp`) |
| `Monitor` | partly | `bash` with `notify_on` wakes the model at a line that matches |
| `PowerShell` | on purpose | Windows uses Git Bash; the rules and checks for commands do not read PowerShell, so a tool would run what they refuse |
| `PushNotification` | on purpose | OnlyBash notifies by itself when a turn ends or waits ([Notifications](tui.md#notifications)); a push to a phone goes through Anthropic's servers |
| `ReportFindings` | on purpose | findings of a review are text that every model can write |
| `Skill` | same | also reads one of the skill's files (`internal/runtime/tools_ext_test.go`) |
| `SubagentHandback` | on purpose | the last answer of a subagent is its report, and is looked through before the conversation reads it ([agents.md](agents.md#what-a-report-may-hold)) |
| `TaskCreate`, `TaskGet`, `TaskList`, `TaskUpdate` | partly | `task_create` and so on while [agent teams](agents.md#agent-teams) are on; else one tool `todo_write`, as Claude Code's older `TodoWrite` |
| `TaskStop` | partly | tool `kill_shell`: shells, MCP calls, workflow runs, and the subagents and teammates that the agent started itself, by name, description or id; Claude Code also names those that another agent started (`internal/server/stop_agent_test.go`) |
| `ToolSearch` | partly | one tool, `mcp`, lists, describes and runs them by server and name; no search by words ([On-demand tools](skills-and-mcp.md#on-demand-tools)) |
| `WebFetch` | same | [web-tools.md](web-tools.md) (`internal/runtime/tools_web_test.go`) |
| `WebSearch` | partly | Anthropic's own search with `"webSearch": "provider"` (test); without it Bing, whose unrelated results are left out and reported as "no good result" (test, [measured](../research/web-search-results.md)); no limit of searches per session |
| `Workflow` | same | tool `workflow` ([workflows.md](workflows.md)); `stallMs` has no effect (`internal/server/scripts_test.go`) |
| `Artifact`, `CodeHost`, `EndConversation`, `ListConnectors`, `ListPlugins`, `ListSkills`, `RemoteTrigger`, `REPL`, `SendUserFile`, `ShareOnboardingGuide`, the claude.ai searches and suggestions (`SearchMcpRegistry`, `SearchPlugins`, `SearchSkills`, `SuggestConnectors`, `SuggestPluginInstall`, `SuggestSkills`) | not for OnlyBash | Anthropic's services |
| `SendFeedback`, `TaskOutput` | not for OnlyBash | removed in Claude Code |

## Hooks

| Event | Status | Difference, and proof |
| --- | --- | --- |
| `PreToolUse` | partly | on `Edit` or `Write` it is asked about the files that a command names, with their path only; what a script changes is not known before ([Hooks on Edit and Write](configuration.md#hooks-on-edit-and-write), `internal/runtime/file_hooks_test.go`) |
| `PostToolUse`, `PostToolUseFailure` | partly | on `Edit` or `Write` it runs for each file that a command changed, as far as snapshots see them (`internal/runtime/file_hooks_test.go`); no `classifierContext` (`internal/runtime/more_hooks_test.go`, `internal/runtime/hook_fields_test.go`) |
| `PermissionRequest` | on purpose | cannot allow what an ask rule sends to you; `updatedPermissions` cannot write `projectSettings`, turn on bypass mode, take `deny` and `ask` rules out of a file or add folders (`internal/runtime/hook_updates_test.go`) |
| `PreCompact` | same | `internal/hooks/run_test.go` |
| `UserPromptSubmit` | same | `internal/hooks/run_test.go`, `internal/hooks/updates_test.go`; the message about a blocked prompt never has the prompt |
| `Stop`, `SubagentStop` | partly | `additionalContext` keeps the agent at work, `continue: false` ends the turn (`internal/hooks/exit_codes_test.go`, `internal/runtime/stop_hooks_test.go`) |
| `SessionStart` | same | runs with the first prompt; `CLAUDE_ENV_FILE`, `initialUserMessage` (`-p`) and `reloadSkills` work (`internal/server/session_hooks_test.go`) |
| `SessionEnd`, `StopFailure` | same | three error names never come ([Hooks](configuration.md#hooks)) (`internal/server/session_hooks_test.go`) |
| `Notification` | partly | eleven of the fourteen kinds (`internal/tui/small_gaps_test.go`, `login_hook_test.go`); the others belong to things OnlyBash does not have |
| `SubagentStart`, `PostCompact`, `PermissionDenied`, `UserPromptExpansion` | same | `internal/hooks/more_events_test.go`, `internal/runtime/more_hooks_test.go` |
| `InstructionsLoaded` | same | at the start, when a file loads later and after a compaction (`internal/runtime/scoped_test.go`, `internal/server/more_hooks_test.go`) |
| `CwdChanged` | partly | with the first prompt after `/cd`, not at once; a `cd` in a command does not change the folder of the next one, so it fires no hook, as it does in Claude Code (`internal/server/session_hooks_test.go`) |
| `Setup` | same | `internal/server/run_flags_test.go`, `internal/hooks/session_env_test.go` |
| `PostToolBatch` | same | `internal/runtime/more_hooks_test.go` |
| `Interrupt` | partly | sources `user` and `system` (`interrupt` of a `PermissionRequest` hook); not `session`, since no session can stop another's turn, and no `rewind` (`internal/server/model_switch_test.go`, `internal/runtime/more_hooks_test.go`) |
| `PreModelSwitch`, `PostModelSwitch` | partly | for `/model` and the API, once the conversation had a turn; no `auto` or `resume`: a fallback holds for one turn, and a conversation keeps its model (`internal/server/model_switch_test.go`) |
| `TaskCreated`, `TaskCompleted` | same | also when a teammate is about to stop with a task in progress (`internal/runtime/more_hooks_test.go`) |
| `FileChanged` | partly | from the first prompt, looked at once a second (`internal/server/hook_watch_test.go`) |
| `ConfigChange` | partly | a block is told, but cannot keep the old settings (`internal/server/hook_watch_test.go`) |
| `WorktreeCreate` | same | `--worktree`, subagents, background sessions (`internal/server/hook_watch_test.go`, `internal/hooks/more_events_test.go`) |
| `WorktreeRemove` | partly | with `exit_worktree` and when you quit; those of subagents stay, as in Claude Code; that of a background session stays too, where Claude Code runs the hook when you delete the session (`internal/server/session_worktree_test.go`) |
| `PreSkillShellCommand` | partly | `tool_name` is always `Bash`; the built-in reviews run fixed git commands without it (`internal/runtime/skill_hooks_test.go`, `internal/hooks/skill_event_test.go`) |
| `Elicitation`, `ElicitationResult` | partly | a form that OnlyBash cannot show is refused before a hook sees it (`internal/runtime/last_hooks_test.go`) |
| `TeammateIdle` | same | `internal/runtime/last_hooks_test.go` |
| `DirectoryAdded` | partly | not before the first prompt; no `register_repo_root` (`internal/server/async_hooks_test.go`) |
| `MessageDisplay` | same | the browser UI shows the original once a conversation is loaded again; a verbose view that is turned on later keeps what was shown (`internal/runtime/message_display_test.go`, `internal/hooks/last_events_test.go`, `internal/tui/message_display_test.go`) |

| Part | Status | Difference, and proof |
| --- | --- | --- |
| before the first run | on purpose | every hook of yours or a project waits for your approval, with `-p` too (**approval**) |
| `type: command`, `if`, `timeout`, `shell`, `args` | partly | on Windows `args` needs the bash of Git for Windows, and a hook without `shell` never runs in PowerShell; matchers are RE2 |
| `type: http`, `onFailure` | on purpose | the approval names the URL, the headers and their variables; no redirects ([Hooks](configuration.md#hooks), `internal/hooks/http_test.go`, `evidence/card-404`) |
| `async` | same | `internal/server/async_hooks_test.go` |
| `type: mcp_tool`, `prompt`; `asyncRewake` | partly | `mcp_tool` not on the events outside a turn; a `prompt` hook without `model` asks the conversation's model ([Hooks](configuration.md#hooks), `internal/hooks/model_test.go`) |
| `type: agent` | partly | without `model` it runs on the conversation's model; its subagent has no `agent` hooks itself ([Hooks](configuration.md#hooks), `internal/server/hook_agent_test.go`) |
| `once` | same | in skills only, `internal/server/file_hooks_test.go` |
| input `session_id`, `prompt_id`, `transcript_path`, `cwd`, `permission_mode`, `model`, `hook_event_name` | same | `internal/hooks/run.go` (run) |
| input `scratchpad_dir`, `effort`, `context_window`, `agent_id`, `agent_type` | partly | `context_window` has the size, as there, but only when the provider's list says it (`internal/hooks/more_events_test.go`) |
| exit codes 0, 2 and others, alone and with JSON | same | [How a command ends](configuration.md#hooks), `internal/hooks/exit_codes_test.go` |
| output `continue`, `stopReason` | partly | the same, but a call that a `PreToolUse` hook stops the turn at does not run (`internal/hooks/exit_codes_test.go`) |
| output `decision`, `systemMessage`, `permissionDecision`, `updatedInput`, `additionalContext`, `sessionTitle` | partly | `permissionDecision: "defer"` waits as there, but a prompt always drops the call, also when its tool is gone (`internal/runtime/defer_test.go`); fields that are not used are named |
| output `suppressOriginalPrompt`, `updatedMCPToolOutput`, `updatedPermissions` | on purpose | see `PermissionRequest` for what `updatedPermissions` cannot do (`internal/hooks/updates_test.go`) |
| input `background_tasks`, `session_crons`, `agent_transcript_path`, `mcp_server`, `permission_suggestions`, `is_interrupt`, `session_title` | partly | an MCP task has no `server` and `tool`; `schedule` is left out where cron has no words for the interval; one suggestion at most, the rule of the prompt (`internal/server/hook_fields_test.go`, `internal/runtime/hook_fields_test.go`) |
| output `updatedToolOutput`, `retry` | same | `internal/runtime/more_hooks_test.go` |
| output `terminalSequence` | partly | of OSC 9, 99 and 777 only notifications and the progress bar; not for hooks between two turns, except `Notification` (`internal/hooks/terminal_test.go`) |
| environment | on purpose | a short list of variables, no provider keys; `CLAUDE_PROJECT_DIR` is there |
| hooks in skills and agent files | partly | each file needs an approval, a project's a trusted repository too (**approval**); not for a plugin's skills (`internal/server/file_hooks_test.go`) |

## Settings

Every key is accepted, except the few named here. One that OnlyBash does not use is
listed by `onlybash config` under "Ignored Claude Code keys".

| Key | Status | Difference, and proof |
| --- | --- | --- |
| order of the files, managed settings, `--settings`, lists that add up | same | [Settings files](configuration.md#settings-files) (`internal/config/config_test.go`) |
| a repository's own `settings.json` | on purpose | only what restricts; the rest is ignored with a warning (**repository**) |
| `env` | partly | wins over the shell, the managed file last ([`env` and the shell](configuration.md#env-and-the-shell)); a repository's file sets only harmless variables, and only where the shell has none. `/cd` gives the old folder's variables back. The daemon reads it when it starts, not when the file is saved |
| `sandbox.filesystem.ask` | partly | the same entries, on Linux only, as the whole sandbox ([Paths that commands ask for](configuration.md#ask-paths)). As there, the question comes after the turn; it is a note with `ctrl+x o` and `ctrl+x y`. A saved yes is the rule for that very path; a wider rule does not open it (`internal/sandbox/ask.go`, `internal/config/sandbox_ask_test.go`) |
| `customHeadersHelper` | partly | for the active provider's requests, not for those to every other one; a failure is in the daemon's log, not in `/status` ([Headers from a command](configuration.md#headers-from-a-command), `internal/config/headers_helper_test.go`) |
| `model`, `fallbackModel`, `apiKeyHelper`, `effortLevel`, `outputStyle`, `skillOverrides`, `editorMode`, `vimInsertModeRemaps`, `cleanupPeriodDays`, `prefersReducedMotion`, `axScreenReader` | same | [Claude Code parity](configuration.md#claude-code-parity) (`internal/config/claudecode_test.go`) |
| `availableModels` | same | everywhere, `--model` and the default model included (run); `internal/config/allowed_models.go` |
| `permissions.*` | partly | `internal/runtime/rules_table_internal_test.go`; `blockReadsOutsideWorkingDirectories` and `blockWritesOutsideWorkingDirectories` refuse commands too, as far as the path is seen ([Keep the agent in the project](configuration.md#keep-the-agent-in-the-project), `internal/runtime/outside_internal_test.go`); Claude Code asks about such commands or leaves them alone, and its sandbox hides the folders |
| managed values that cannot be read | partly | the restrictive value, as on Claude Code's page ([Managed values that cannot be read](configuration.md#managed-values-that-cannot-be-read), `internal/config/mode_locks_test.go`); in `sandbox`, `permissions.deny`, `permissions.ask`, `autoMode.soft_deny`, `autoMode.hard_deny`, `availableModels`, `deniedModels`, `deniedMcpServers` and `blockedMarketplaces` a wrong type stops every turn instead (**on purpose**) |
| `disableAutoMode` at the top level | same | as inside `permissions` (`internal/config/claudecode.go`, `internal/config/limits_test.go`) |
| `sandbox` | on purpose | a form of its own with `mode`, off by default (**defaults**); Claude Code's `{"enabled": true}` turns it on too, from your own or the managed settings, and its keys are translated (`internal/config/limits.go`) |
| `sandbox.excludedCommands`, `allowManagedExcludedCommandsOnly` | partly | the same entries and the same shapes that stay inside ([Commands that stay out](configuration.md#commands-that-stay-out), `internal/runtime/excluded_commands_internal_test.go`); a repository's list does nothing (**repository**), and a managed `allowUnsandboxed: false` ends the users' lists |
| `sandbox.filesystem.allowRead`, `sandbox.credentials.preset` | same | the same list of logins is hidden, on Linux; the agent's file tools do not read them either; not from a project (`internal/sandbox/logins.go`, `internal/sandbox/policy_test.go`) |
| `sandbox.network.allowedDomains`, `deniedDomains` | partly | the same entries, on Linux, from your own and the managed settings; through a proxy for HTTP and HTTPS, not for SSH; a host that is not listed is refused and offered after the turn, not asked about while the command waits, in every mode, `bypassPermissions` too; `WebFetch(domain:…)` rules do not count for commands, except [the managed ones](configuration.md#only-listed-hosts) (`internal/sandbox/hosts.go`) |
| `sandbox.network.strictAllowlist`, `allowManagedDomainsOnly` | partly | the same sources and the same refusal without a question ([Only listed hosts](configuration.md#only-listed-hosts)); `WebFetch(domain:…)` rules count for the second key only; where there is no sandbox, commands do not run instead of running with every host open, unless `failIfUnavailable` is `false` (`internal/config/hosts.go`, `internal/server/sandbox_hosts.go`) |
| `sandbox.network.allowUnixSockets`, `allowLocalBinding`, `allowMachLookup` | not for OnlyBash | they count on macOS alone there too, where OnlyBash has no sandbox; named at the start |
| `sandbox.network.allowAllUnixSockets`, `httpProxyPort`, `socksProxyPort`, `tlsTerminate` | on purpose | not used, and named at the start: the first opens the Docker socket and with it the computer, a proxy of your own would take the place of the one that checks the hosts, and nothing here needs to read what goes through it |
| the other keys of `sandbox.network`, such as `allowLocalPorts`; `sandbox.allowNewRepositories` (macOS) | missing | named at the start; the sandbox is for Linux |
| `permissions.webFetchAllowRulesSkipAsk`, `pluginRedirects` | missing | managed settings; an ask rule for `WebFetch` asks also about a site that is allowed |
| `sandbox.credentials.files`, `envVars` | same | with `"mode": "deny"`; a `mask` entry is hidden too, since no proxy here opens TLS to put the real value in, and `awsPairs`, `sigv4` and `allowPlaintextInject`, which belong to that proxy, are named at the start; user and managed settings only ([Command sandbox](configuration.md#command-sandbox), `internal/config/sandbox_credentials_test.go`, `internal/server/sandbox_credentials_test.go`) |
| `autoCompactEnabled`, `autoCompactWindow`, `promptCacheTtl`, `fileCheckpointingEnabled` | same | read under OnlyBash's names (`internal/config/claudecode.go`, `internal/config/claudecode_test.go`) |
| `modelSettings`, `maxEffortLevel` | same | with `autoCompactWindow` (`internal/config/compact_model_test.go`); the limit is `internal/server/restrict_test.go` |
| `allowedMcpServers`, `deniedMcpServers`, `allowManagedMcpServersOnly` | on purpose | a repository's list of allowed servers only takes away ([Which servers may start](skills-and-mcp.md#which-servers-may-start)); `internal/config/restrict_test.go` |
| `allowManagedPermissionRulesOnly` | same | the `allowed-tools` of a `--plugin-dir` do not count either (`internal/config/restrict_test.go`) |
| `strictKnownMarketplaces`, `blockedMarketplaces` | partly | held for a plugin from an address or folder too; no `settings`, `file` and `skills-dir` ([plugins.md](plugins.md#what-an-administrator-allows)) |
| `hooks`, `disableAllHooks`, `allowManagedHooksOnly` | on purpose | with an approval; managed hooks need `enableHooks`, but not those in the administrator's skill and agent files (**approval**) |
| `enabledMcpjsonServers`, `disabledMcpjsonServers`, `enableAllProjectMcpServers` | same | an approval ends when the server changes (`internal/config/mcp_approval_test.go`) |
| `enabledPlugins`, `extraKnownMarketplaces` | on purpose | a project only suggests (**repository**) |
| `autoMemoryEnabled`, `autoMemoryDirectory`, `disableSkillShellExecution`, `preferredNotifChannel` | same | `internal/config/memory_test.go` |
| `statusLine` | same | [Status line](tui.md#status-line) (`internal/tui/statusline_test.go`) |
| `deniedModels`, `disableBundledSkills`, `requiredMinimumVersion`, `requiredMaximumVersion` | same | `deniedModels` and the versions count in the managed settings only (run) |
| `strictPluginOnlyCustomization` | same | also `--settings` hooks and servers written out in agent files are locked ([Only what plugins bring](configuration.md#only-what-plugins-bring), `internal/config/plugin_only_test.go`, `internal/hooks/plugin_only_test.go`, `internal/server/plugin_only_test.go`) |
| `enforceAvailableModels` | on purpose | always so: the default model is one that `availableModels` lets through, else the first of the provider's that it does (`defaultModelIn` in `internal/server/models.go`); the key is listed as ignored |
| `allowedHttpHookUrls`, `httpHookAllowedEnvVars` | on purpose | a project's lists can only limit (`internal/hooks/http_test.go`) |
| `attribution`, `includeCoAuthoredBy` | partly | OnlyBash adds no line by default; what is set is an instruction to the model (`internal/config/claude_settings_test.go`) |
| `includeGitInstructions` | not for OnlyBash | there are no such instructions and no git snapshot in the prompt to turn off |
| `language`, `claudeMd`, `claudeMdExcludes` | same | a committed file's excludes do not count (**repository**); `language` is that of the answers, `interfaceLanguage` the terminal's own ([i18n.md](i18n.md)) (`internal/config/claude_settings_test.go`) |
| `pluginConfigs` | same | yours and the managed ones ([Options](plugins.md#options), `internal/config/plugin_options_test.go`) |
| `respectGitignore`, `fileSuggestion`, `companyAnnouncements` | same | `evidence/card-p18-settings`; not from a committed file, except the first (`internal/tui/file_suggestion_test.go`) |
| `agent` | same | in a project's files only in a repository you trust ([A whole conversation as an agent](agents.md#a-whole-conversation-as-an-agent), `internal/server/main_agent_test.go`) |
| `plansDirectory` | not for OnlyBash | a plan is an answer, not a file |
| `askUserQuestionTimeout` | same | [Questions that nobody answers](tui.md#questions-that-nobody-answers), `internal/tui/small_gaps_test.go` |
| `minimumVersion`, `autoUpdatesChannel` | same | for `onlybash update`, since nothing updates by itself; `stable` is the newest release that is a week old; not from a repository; there is no row in `/config` ([Updating](configuration.md#updating), `internal/update/channel_test.go`) |
| `defaultShell` | same | unset it is `$SHELL`, not Bash; there is no PowerShell tool to turn on first, and a repository's file does not count ([Screen settings](tui.md#screen-settings), `internal/tui/default_shell_test.go`) |
| `bashOutputMaxChars` | same | failed commands included (`internal/runtime/tools_memory_test.go`) |
| `taskOutputMaxChars` | not for OnlyBash | Claude Code took it out in 2.1.277 |
| `autoMode` | same | a model judges ([Auto mode](configuration.md#what-auto-mode-blocks), `internal/server/auto_judge.go`); the agent is told your own entries and deny rules (`internal/runtime/own_rules.go`), and the judge that a file written as a whole loses nothing, or that one the agent never opened loses half of its words or more (`internal/runtime/auto_judge_edits.go`, `internal/config/auto_mode_test.go`) |
| `useAutoModeDuringPlan` | same | [Plan mode](configuration.md#plan-mode), `internal/runtime/plan_commands_test.go` |
| `alwaysThinkingEnabled` | same | also in `/config`; a repository can only turn thinking off (`internal/server/thinking_test.go`, `internal/tui/thinking_test.go`) |
| `showThinkingSummaries` | same | in `Ctrl+O`; the conversation itself has no line for the thinking ([What Claude thinks](configuration.md#what-claude-thinks), `internal/model/thinking_summary_test.go`) |
| `promptSuggestionEnabled`, `awaySummaryEnabled` | same | the first is off by default, as in Claude Code with other providers; from a committed file only `false` counts (`internal/config/aside_test.go`) |
| `autoContinueAtUsageLimit` | same | with any provider that names the end of its limit, not only a subscription; `/rate-limit-options` starts and ends a wait by hand (`internal/tui/local_menu_test.go`), and offers another model instead of credits or another plan; `/model` ends the wait and does not go on by itself ([When a rate limit stops the turn](tui.md#when-a-rate-limit-stops-the-turn), `internal/tui/limit_wait_test.go`) |
| `spinnerVerbs`, `spinnerTipsEnabled`, `showTurnDuration`, `terminalProgressBarEnabled`, `terminalTitleFromRename`, `emojiCompletionEnabled` | same | [Screen settings](tui.md#screen-settings), `internal/tui/screen_settings_test.go` |
| `timeFormat`, `timeZone` | partly | the end of a turn (`done 18:05`), the transcript view and reminders (`internal/tui/screen_settings_test.go`); without a format, 24 hours, where Claude Code follows the locale at the end of a turn |
| Markdown in answers | partly | headings, lists, quotes, links, code and tables ([Elements](tui.md#elements)); code is coloured for the languages met most, not for all that Claude Code knows, and `Ctrl+O` shows the marks; [wide tables](tui.md#wide-tables) go sideways with the mouse, `ONLYBASH_HORIZONTAL_SCROLL=0` wraps them; `internal/tui/table_slide_test.go`, `internal/tui/markdown.go`, `internal/tui/code_colours_test.go` |
| `owner/repo#123` as a link, `FORCE_HYPERLINK` | same | in answers, on the host of the git remote ([Elements](tui.md#elements)); which terminals count as known is OnlyBash's own list; `internal/tui/issue_links_test.go` |
| `syntaxHighlightingDisabled` | same | code blocks and `/diff` ([Screen settings](tui.md#screen-settings)), `Ctrl+T` in `/theme`; the lines shown under a finished edit are always dim (`internal/tui/code_colours_test.go`) |
| `viewMode`, `autoScrollEnabled`, `maxProseWidth` | same | [Screen settings](tui.md#screen-settings), `internal/tui/focus_test.go` |
| `verbose`, `--verbose` without `-p` | partly | tool calls are unfolded, but long output is still cut; `Ctrl+O` has all of it |
| `copyOnSelect` | same | `internal/tui/selection.go` (`internal/tui/selection_test.go`) |
| `respondToBashCommands` | same | [Shell mode](tui.md#elements), `internal/tui/shell_complete_test.go`; output that waits for the next prompt goes into its conversation when you leave it, also when a turn that has it is stopped before reading it, `internal/tui/shell_output_test.go` |
| `externalEditorContext` | same | in `settings.json`, not `~/.claude.json`; after `/resume` there is an answer to show only once the agent has given one; `internal/tui/screen_extras_test.go` |
| `footerLinksRegexes` | same | [Links in the footer](tui.md#links-in-the-footer); of a tool's result only the lines on the screen are looked at, and patterns are Go's, without lookahead |
| `spinnerTipsOverride` | same | [Tips of your own](tui.md#tips-of-your-own), `internal/config/screen_extras_test.go` |
| `idleCompaction` | same | [Compaction while you are away](tui.md#compaction-while-you-are-away); after `--resume` and `/resume` of such a conversation a menu offers the summary, where Claude Code makes it without a word (`internal/tui/local_menu_test.go`). Not in an attached window |
| `precomputeCompactionEnabled` | on purpose | it saves the wait for a compaction, and pays for summaries that may never be used |
| `bashEditDiffEnabled` | same | from the snapshots, so also outside Git, but only in the folder of the conversation; without them (`fileSnapshots: false`) there is none ([What a command changed](tui.md#what-a-command-changed), `internal/snapshot/changes_test.go`) |
| `diffTool` | not applicable | it chooses between the terminal and a connected VS Code or JetBrains IDE, and OnlyBash connects to none |
| `tui` | not applicable | it chooses between two renderers; OnlyBash has the full-screen one, and plain lines with `axScreenReader` |
| `spellcheck` | same | the checker runs for new words only and ends again, so a word added to its dictionary counts from the next one on; when nothing can be checked the line above the prompt says why, once ([Spelling](tui.md#spelling), `internal/spell/spell_test.go`, `internal/tui/spellcheck_test.go`) |
| `voice`, `voiceEnabled` | not for OnlyBash | see `/voice` |
| `wheelScrollAccelerationEnabled` | same | also off by default in Terminal.app, Ghostty and Rex; how much a fast turn adds (up to three times as far) is our own choice, since Claude Code's pages do not say it ([Scroll speed](tui.md#scroll-speed), `internal/tui/scroll_fast_test.go`) |
| `worktree` | on purpose | `baseRef`, but subagents start from the current commit unless it is set: here they get a worktree without asking for one, so they must see what is not pushed. `symlinkDirectories` and `sparsePaths` are the same, but only folders that git ignores are linked (`internal/worktree/folders_test.go`). `bgIsolation: "none"` holds for copies made with `/fork` (`internal/server/own_tree_test.go`); a session of `--bg` works in the folder it is started in. `location` is missing: by the documentation it places the worktrees of the desktop app's sessions over SSH, and there is no such app |
| `.worktreeinclude` | same | `internal/worktree/base_test.go` |
| `ultracode`, `workflowKeywordTriggerEnabled`, `workflowSizeGuideline` | same | a repository may only switch the first two off; [workflows.md](workflows.md#ultracode) (`internal/tui/ultracode_test.go`, `internal/tui/effort_look_test.go`) |
| `enableWorkflows` | same | on when unset, for everyone; a repository can only turn workflows off (`internal/server/thinking_test.go`) |
| `teammateMode` | on purpose | teammates run in the one window, as with `in-process`; see agent teams under [Subagents](#subagents) |
| account, claude.ai, desktop, Chrome, artifacts, AWS and Google keys, `otelHeadersHelper` | not for OnlyBash | [settings-keys.txt](../research/claude-code-settings/settings-keys.txt) lists the keys |

## Environment variables

[env-vars.md](env-vars.md) lists Claude Code's variables with what OnlyBash does. In short:

| Variables | Status | Difference, and proof |
| --- | --- | --- |
| `ANTHROPIC_API_KEY`, `_AUTH_TOKEN`, `_BASE_URL`, `_CUSTOM_HEADERS`, `_BETAS`, `_MODEL`; proxies and certificates; `API_TIMEOUT_MS`; `BASH_*`; `MCP_TIMEOUT`, `MCP_TOOL_TIMEOUT`, `MAX_MCP_OUTPUT_TOKENS`; prompt caching and compaction | same | [env-vars.md](env-vars.md) (`internal/config/claudecode_test.go`) |
| Numbers | same | `64000`, `64_000` and `64e3` are read; where Claude Code takes plain digits only (nesting and number of subagents, `CLAUDE_CODE_WEBFETCH_CACHE_TTL_MS`), so does OnlyBash. `onlybash doctor` names a variable that is not a number (`internal/envvar/envvar_test.go`) |
| `API_TIMEOUT_MS`, `CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH` | same | 10 minutes until the answer begins, `0` for no limit; 3 levels. The first also sets how long an answer that has begun may be silent |
| `CLAUDE_CODE_MAX_TOOL_USE_CONCURRENCY` | partly | 8 without it, where Claude Code has no limit; only calls that read run side by side |
| `CLAUDE_CODE_…` | on purpose | read as `ONLYBASH_…`, so that they do not leak from a Claude Code that starts OnlyBash |
| `ANTHROPIC_DEFAULT_HAIKU_MODEL`, `…_SONNET_…`, `…_OPUS_…`, `…_FABLE_…` | same | with the anthropic provider; without them the newest of the family in the provider's list (`internal/server/model_alias_test.go`) |
| `CLAUDE_CODE_DISABLE_1M_CONTEXT` | same | `ONLYBASH_DISABLE_1M_CONTEXT`; a model that sends no window in the list is not known to have one (`internal/server/context_window_test.go`) |
| `ANTHROPIC_SMALL_FAST_MODEL` | on purpose | deprecated in Claude Code; OnlyBash has no separate small model |
| `MAX_THINKING_TOKENS`, `MAX_STRUCTURED_OUTPUT_RETRIES` | same | `0` and a positive number of the first; the number itself is for models with a fixed budget, where OnlyBash sends the effort (`cmd/onlybash/thinking_test.go`, `internal/runtime/structured_retries_test.go`) |
| `ENABLE_TOOL_SEARCH` | same | unset means `true`. With a real model 36 of 36 tasks were solved by name and 36 of 36 with the tools sent whole ([evidence](../evidence/card-p42-by-name/README.md), `internal/runtime/mcp_loading_test.go`) |
| Bedrock | partly | the InvokeModel API with the same variables and settings ([Amazon Bedrock](config-guide.md#amazon-bedrock)), never tried with a real account; no Mantle endpoint, no set-up wizard (`internal/model/bedrock_test.go`, `internal/cloud/aws/creds_test.go`) |
| Vertex | partly | the same variables and settings ([Google Cloud](config-guide.md#google-cloud-vertex-ai)), never tried with a real account; no certificate-based workload identity, no set-up wizard (`internal/model/vertex_test.go`, `internal/cloud/google/google_test.go`) |
| Foundry | partly | the same variables ([Azure](config-guide.md#azure)), never tried with a real account; no certificate of a service principal, no `modelOverrides` for names of deployments (`internal/model/azure_test.go`, `internal/cloud/azure/azure_test.go`) |
| OpenTelemetry | partly | metrics and eight kinds of events over OTLP/HTTP with the same names, turned on by `ONLYBASH_ENABLE_TELEMETRY`; no `code_edit_tool.decision` (there are no edit tools), other events, traces, gRPC, Prometheus or console; `service.name` is `onlybash`; a project can set none of the variables. [monitoring.md](monitoring.md), `internal/telemetry/telemetry_test.go`, `internal/telemetry/events_test.go`, `internal/server/telemetry_test.go` |

## Permission modes and rules

| Part | Status | Difference, and proof |
| --- | --- | --- |
| `default` (`manual`), `acceptEdits`, `plan`, `dontAsk`, `bypassPermissions` | same | `internal/runtime/permissions.go`; [plan mode](configuration.md#plan-mode) lets tests and builds run after the judge's or your yes (`internal/runtime/plan_commands_test.go`) |
| `auto` | on purpose | fixed rules and then a model that judges, and it is the default; "go ahead" in words reaches the judge, and after a fixed rule it brings a question (`internal/runtime/auto_go_ahead_test.go`, [What auto mode blocks](configuration.md#what-auto-mode-blocks)) |
| deny over ask over allow | same | an ask rule asks in every mode, bypass mode included, also for commands that only read; where nobody can answer the call is refused (`internal/runtime/permissions_test.go`, `internal/server/settings_flag_test.go`) |
| `Bash(…)` with `*`, compound commands, wrappers, redirections | same, with one difference on purpose: `deny` and `ask` also read the script of `sh -c '…'` and `eval`, which Claude Code leaves out. A model reaches for them after a refusal, and it only refuses or asks more. A quoted heredoc is read too, so a commit message that names a denied command is refused; Claude Code leaves that text out | `internal/runtime/rules_table_internal_test.go` |
| `Read(…)`, `Edit(…)`, `Write(…)` | on purpose | judged by what a command names; a program that opens a file by itself is not seen ([What path rules see](configuration.md#what-path-rules-see-in-a-command)) |
| `Edit`, `Write`, `Read`, `Grep` without a pattern, in deny | on purpose | there is no such tool, so nothing is taken away; it is said at the start and by `config check` (run) |
| `!` in a path rule | same | per file, as documented; not in agent files and skills ([What path rules see](configuration.md#what-path-rules-see-in-a-command)) (`internal/runtime/permission_rules_internal_test.go`) |
| `WebFetch(domain:…)`, `mcp__server__*` | same | `internal/runtime/permission_rules_internal_test.go` |
| `Skill(…)`, `Agent(…)`, `Tool(parameter:value)` | same | `Agent(model:…)` in any letter case (`internal/runtime/rules_call_internal_test.go`); for a parameter of an MCP tool see `internal/runtime/rules_mcp_param_test.go` |
| `Cd(…)` | same | `internal/runtime/cd_rules.go`; [permissions](configuration.md#where-cd-may-go) (`internal/runtime/cd_rules_test.go`) |
| dangerous removals | same | [Dangerous removals](configuration.md#dangerous-removals) (`internal/rmcheck/rmcheck_test.go`) |
| `Yes, and switch to auto mode` | same | in manual and accept edits mode, not for what an ask rule or a hook wants asked; nor in the question of a subagent, whose mode is its own (`internal/runtime/switch_auto_test.go`) |
| comment with an answer, "don't ask again" | same | `internal/tui/question_comment.go` (`internal/tui/question_comment_test.go`) |
| text typed while a question is open | on purpose | it becomes a draft, and its Enter is no answer; Claude Code's pages do not say what happens there (`internal/tui/question_typed_test.go`) |
| approving, trusting, configuring a plugin and deleting conversations from a command of the agent | on purpose | refused in every mode ([What only you can do](configuration.md#what-only-you-can-do)). In Claude Code bypass mode runs commands without asking, with the few exceptions it lists, and `claude …` commands are not among them |
| trusting a folder | partly | asked in a git repository, and elsewhere when the folder's own `settings.local.json` sets something risky; as a dialog that names the settings files and marks those that can run commands. Claude Code listed files too until 2.1.353, which names only the folder. The dialog starts on the no (`cmd/onlybash/trust_dialog_test.go`, [Trusting a folder](configuration.md#trusting-a-folder)) |

## MCP

| Part | Status | Difference, and proof |
| --- | --- | --- |
| stdio, HTTP, SSE, WebSocket | same | [MCP servers](skills-and-mcp.md#mcp-servers), `internal/mcp/transport_ws_test.go` |
| calls that take long go to the background | same | but for `CLAUDE_AUTO_BACKGROUND_TASKS` with `-p` ([MCP servers](skills-and-mcp.md#mcp-servers)) (`internal/runtime/mcp_background_internal_test.go`) |
| long results go to a file, `anthropic/maxResultSizeChars` | same | also failures, which Claude Code cuts to 10,000 characters, and results with pictures ([Long results](skills-and-mcp.md#mcp-servers), `internal/runtime/mcp_long_result_internal_test.go`) |
| scopes, `.mcp.json`, `${VAR:-default}` | same | `doctor` names an unset variable too; one that reads as empty is named, there without a warning; [logins that read as empty](skills-and-mcp.md#logins-that-read-as-empty) are also the keys of the other providers; `internal/mcp/unset_test.go` |
| approval of a project's servers | same | also bound to the content (`internal/config/mcp_approval_test.go`) |
| packages without a version | on purpose | a warning (**npx**) |
| OAuth, also without a browser | partly | [Signing in](skills-and-mcp.md#signing-in-with-oauth); `"auth": "oauth"` or an `"oauth"` object is needed; asked also during a call; [a client of your own](skills-and-mcp.md#a-client-of-your-own) with port, secret and metadata address, but signing out deletes the secret too, there is no keychain, and no Client ID Metadata Document; `internal/mcp/client_secret_test.go` |
| `headersHelper`, `cwd` | same | a server that still refuses is shown as failed, not as needing sign-in (`internal/mcp/helper_test.go`) |
| tools | partly | names, output limit; a schema that the Anthropic API or the OpenAI API refuses is made one object, or the tool is left out, named in `/mcp`, and the model is told which; no second try without a schema that is refused all the same; long names are shortened, not left out ([MCP servers](skills-and-mcp.md#mcp-servers), `internal/mcp/tool_schema_test.go`, `internal/mcp/tool_schema_openai_test.go`, `internal/server/mcp_schema_test.go`); `readOnlyHint` and `idempotentHint` as there, but a call that somebody or auto mode's judge decides on runs alone (`internal/runtime/mcp_reads_test.go`, `internal/mcp/hints_test.go`) |
| `anthropic/requiresUserInteraction` | same | asked for every call, in every mode ([MCP servers](skills-and-mcp.md#mcp-servers), `internal/runtime/tool_person_test.go`) |
| `timeout` of a server, limits of a silent one | same | also `mcp add --timeout`; a call to a server by URL may take 5 minutes to begin its answer, there 60 seconds; an `MCP_TOOL_TIMEOUT` below 1000 counts as it is ([How long a server may take](skills-and-mcp.md#how-long-a-server-may-take), `internal/mcp/limits_test.go`) |
| `alwaysLoad`, `anthropic/alwaysLoad` | same | [On-demand tools](skills-and-mcp.md#on-demand-tools) (`internal/mcp/reason_test.go`, `internal/server/agent_mcp_test.go`) |
| the model hears of a server that failed | same | also without tool search, once, in OnlyBash's words and not the server's (`internal/runtime/mcp_loading_test.go`) |
| resources, prompts | same | [Resources and prompts](skills-and-mcp.md#resources-and-prompts) (`internal/server/mcp_offers_test.go`) |
| elicitation | same | forms, also with several choices, and links to open ([Questions of a server](skills-and-mcp.md#questions-of-a-server)) (`internal/mcp/elicit_test.go`) |
| roots | same | the project's and the additional folders ([Changed tools](skills-and-mcp.md#questions-of-a-server)) (`internal/server/mcp_roots_test.go`) |
| `list_changed` | same | [Changed tools](skills-and-mcp.md#questions-of-a-server) (`internal/mcp/modern_test.go`) |
| reconnecting | partly | a first connection by URL is tried again with growing waits; a lost one with the next call, once (`internal/mcp/hints.go`), up to five times in the background, and after a failure that can pass for up to a day, as `retrying` in `/mcp` (`internal/mcp/return_test.go`, `unused_test.go`); with `-p` for as long as OnlyBash's daemon runs, up to a day too, where Claude Code stops after about half an hour for most servers |
| protocol 2026-07-28 (no handshake) | same | [Versions of MCP](skills-and-mcp.md#versions-of-mcp); `MCP_PROTOCOL_NEGOTIATION`; `MCP_SDK_GENERATION=v1` does not weaken the checks when you sign in; a server that does not answer is asked again by the next daemon, not after 7 days; `internal/mcp/modern_test.go` |
| channels | partly | `--channels` takes any plugin and `server:NAME`, not only plugins of a list, so there is no `--dangerously-load-development-channels`; a permission question is not sent to a channel, as nothing but you may answer one here ([Channels](skills-and-mcp.md#channels), `internal/server/channels_test.go`) |
| events of a server (`McpEvents`) | missing | not built: a public beta that needs a claude.ai account and the MCP version 2026-07-28; a channel does the same with every account |
| tasks on the server | missing | not built: an extension of MCP. A call that takes long goes to the background after two minutes all the same ([How long a server may take](skills-and-mcp.md#how-long-a-server-may-take)) |
| claude.ai connectors | not for OnlyBash | |

## Subagents

| Part | Status | Difference, and proof |
| --- | --- | --- |
| files in `.claude/agents`, `~/.claude/agents`, plugins | partly | from the start folder up to the repository (`internal/server/agents_above_test.go`); from about 15,000 tokens of descriptions the rest is listed by name; those of `--add-dir` folders after the project's (`internal/server/added_dirs_test.go`); the administrator's first, only from files that are root's (`internal/config/managed_files_test.go`); your own before the project's ([agents.md](agents.md); P121) |
| `name`, `description`, `tools`, `disallowedTools`, `permissionMode`, `model`, `effort`, `isolation` | partly | they only narrow; a name has at most 256 characters, and the model reads 1,536 of a description; `disallowedTools: Bash(git push *)` takes away those commands, not `bash`; `sonnet` and the like are the newest of that family that the provider lists; `disallowedTools: Edit, Write` does not stop `bash` (**P58**, use `permissionMode: plan`) |
| `maxTurns`, `skills`, `omitClaudeMd`, `color` | same | [agents.md](agents.md#fields); `color` in the panel, not in the transcript (`internal/server/agent_fields_test.go`) |
| `mcpServers` | partly | a server written out in a project's file waits for an approval of what it is, not for the trust in the folder; none with OAuth ([Servers of its own](agents.md#servers-of-its-own), `internal/server/agent_mcp_test.go`) |
| `memory` | partly | through the tool `auto_memory`, not with file tools; `user` in a repository's file needs its trust |
| `background` | same | agents are always in the background, so `true` changes nothing (`internal/runtime/tools_task.go`) (run) |
| `hooks` | partly | after an approval; not from `--agents` ([Hooks](configuration.md#hooks)) |
| `initialPrompt` | same | for `--agent` and the setting `agent`; not with `--input-format stream-json` (`internal/server/main_agent_test.go`) |
| `autoCompactWindow`, `experimental.cacheTtl` | same | [agents.md](agents.md#fields) (`internal/server/agent_fields_test.go`, `internal/agentdefs/agentdefs_test.go`) |
| scan of a subagent's report | same | the line before a report has other words; also for a teammate and a session that the agent started ([agents.md](agents.md#what-a-report-may-hold), `internal/runtime/agent_report_internal_test.go`) |
| built-in `Explore` and `Plan` | partly | `bash` runs only commands that read, not every command the conversation may run; they can be written to again; the other built-in agents (`claude`, `statusline-setup`, `claude-code-guide`) are missing ([Built in](agents.md#built-in), `internal/server/explore_plan_test.go`) |
| model of a call, a file, `CLAUDE_CODE_SUBAGENT_MODEL`, `…_FORCE` | partly | a call takes a full id too; `opus` in a file is the newest, also when the conversation runs on an older Opus; with `…_FORCE` a skill with `model: inherit` is on the forced model too ([Model](agents.md#model), `internal/server/subagent_model_test.go`) |
| limit of subagents at once, `CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS` | same | ultracode lifts it, too ([How many at once](agents.md#how-many-at-once)) |
| effort of a call, a file, `CLAUDE_CODE_SUBAGENT_EFFORT` | same | [Effort](agents.md#effort) (`internal/server/explore_plan_test.go`) |
| worktree for each | on purpose | on by default in a git repository (`subagentWorktrees`) |
| in the foreground | on purpose | always in the background (the owner's rule, `internal/runtime/tools_task.go`) |
| with the conversation (`/subtask`) | partly | the model does not start one by itself ([`/fork` and `/subtask`](tui.md#fork-and-subtask)) |
| agent teams | on purpose | off by default, too; shared task list, teammates that stay, messages by name. No split panes: they need tmux or iTerm2, and here every teammate has its row and its view in the one window, on every terminal. No approval of a teammate's plan by the lead: Claude Code approves such a plan without a person having seen it, and here a plan is approved by a person ([Agent teams](agents.md#agent-teams)) |

## Skills and commands

| Part | Status | Difference, and proof |
| --- | --- | --- |
| folders, `SKILL.md`, `commands/*.md`, files beside it | partly | those of `--add-dir` folders with their folder's name before a taken one ([Skills of added folders](skills-and-mcp.md#skills-of-added-folders)); the administrator's first ([From the administrator](skills-and-mcp.md#from-the-administrator)); folders below the start folder count from the first command that names a file there, without their `commands`, of which Claude Code's pages say nothing either; with the same skill in two folders from the start folder up only the nearest is offered ([Skills of folders below](skills-and-mcp.md#skills-of-folders-below), `internal/server/skills_below_test.go`) |
| `name`, `description`, `argument-hint`, `allowed-tools`, `disable-model-invocation`, `user-invocable` | partly | `allowed-tools` of a project's skill need a trusted repository, there also an untrusted one counts (`internal/runtime/skill_allows_test.go`); a name has letters and digits of any alphabet, `-`, `_` and `.`, but no blanks (`internal/skills/names_test.go`) |
| `disallowed-tools` | same | [Skills](skills-and-mcp.md), `internal/skills/fields_test.go` |
| `when_to_use`, `arguments`, `model`, `effort` | same | `internal/skills` (`internal/skills/fields_test.go`) |
| `paths` | same | named with the first command that uses a matching file (`internal/runtime/scoped_test.go`) |
| `context: fork`, `agent`, `background` | same | [A skill in a subagent](skills-and-mcp.md#a-skill-in-a-subagent) (`internal/server/fork_test.go`) |
| the list of skills for the model | on purpose | every name, as there. Where descriptions do not fit, the longest are shortened, not those of the least used skills left out: that would change the tools, and lose the cache, in the middle of a conversation. The limit is 16,000 characters, not a share of the window (`internal/skills/listing_test.go`) |
| `hooks` | partly | after an approval; not of a plugin's skill ([Hooks](configuration.md#hooks)) |
| `shell` | partly | bash runs the commands, as in Claude Code without its PowerShell tool |
| `$ARGUMENTS`, `$0`, `$ARGUMENTS[0]` | same | `internal/skills` (`internal/skills/skills_test.go`) |
| `${CLAUDE_SKILL_DIR}`, `${CLAUDE_SESSION_ID}`, `${CLAUDE_EFFORT}`, `${CLAUDE_PROJECT_DIR}` | same | a variable inside an argument stays text (`internal/skills/fields_test.go`) |
| several skills in one message | partly | of the bundled ones only `/run` and `/verify` go with others; Claude Code's page names `/code-review` and `/loop` as two that end the row and does not list the rest ([Several skills](skills-and-mcp.md#several-skills-in-one-message), `internal/runtime/stacked_skills_test.go`) |
| `` !`command` `` | on purpose | arguments are quoted; a project's skill needs a trusted repository ([Commands in a skill](skills-and-mcp.md#commands-in-a-skill)) |
| skills from MCP servers | partly | "don't ask again" for a version ends with the conversation; no `disableDirectMcpSkills`; also with `-p` ([Skills of a server](skills-and-mcp.md#skills-of-a-server), `internal/server/mcp_skills_test.go`) |

## Plugins

| Part | Status | Difference, and proof |
| --- | --- | --- |
| skills, commands, agents, hooks, MCP servers | same | [plugins.md](plugins.md) (`internal/plugins/plugins_test.go`) |
| marketplaces from git or a folder | same | `internal/plugins/plugins_test.go` |
| marketplace entries of the types `npm`, `archive`, `command` | on purpose | refused with the reason; only git and folders, and nothing runs before the review |
| automatic installation and updates | on purpose | only when you ask |
| `userConfig`, output styles, themes | same | [Options](plugins.md#options), `internal/config/plugin_options_test.go` |
| dependencies | partly | installed after one question; no search for an older version that fits (`internal/plugins/options_test.go`) |
| `bin/` | same | last in the `PATH`; not in a repository you do not trust ([Programs](plugins.md#programs-for-the-agents-commands), `internal/server/monitors_test.go`) |
| `.mcpb`, `.dxt` | partly | in a plugin that is installed; not from an address, not of the type `uv`, not with `--plugin-dir` ([MCP bundles](plugins.md#mcp-bundles), `internal/plugins/bundle_test.go`) |
| language servers | partly | only in a git repository you trust ([Language servers](plugins.md#language-servers)) |
| workflows | same | [workflows.md](workflows.md) (`internal/server/scripts_bundled_test.go`) |
| monitors | partly | from the first prompt, at most 30 lines a minute; they stop with the plugin and when no terminal is left; plugin variables are the shell's own, so not inside single quotes ([Monitors](plugins.md#monitors), `internal/server/monitors_test.go`) |
| a plugin installed in another terminal | same | loaded with the next prompt, without `/reload-plugins` (`internal/tui/monitors_test.go`) |
| mods | missing | P22 |

## Memory

| Part | Status | Difference, and proof |
| --- | --- | --- |
| `CLAUDE.md`, `.claude/CLAUDE.md`, `CLAUDE.local.md`, `~/.claude/CLAUDE.md` | same | from all folders above, too; outside the home folder only what nobody else can write ([Folders above the project](configuration.md#folders-above-the-project), `internal/memory/above_test.go`) |
| what stays after a compaction: the approved plan, used skills, what runs in the background | same | 5,000 tokens of each skill and 25,000 of all, the newest first; an automatic summary takes at most half of the conversation for it. What is cut or left out is named (`internal/runtime/compact_skills_test.go`) |
| after a compaction the paths of the last five files that changed | same | of the files that commands in the conversation named (`internal/runtime/compact_changed_test.go`) |
| automatic compaction stops when the context is full again right after each summary | same | after three in a row (`internal/runtime/compact_refill.go`) |
| the section `Compact instructions` of `CLAUDE.md` | same | also of `AGENTS.md` (`internal/runtime/compact_whole_test.go`) |
| `AGENTS.md` | partly | loaded besides `CLAUDE.md` (run); Claude Code reads it only when there is no `CLAUDE.md`, unless you choose both |
| your own `CLAUDE.md` and rules as links, also to folders | same | not through a link that a project can change, nor where other users may write ([Project memory](configuration.md#project-memory), `internal/memory/own_test.go`). A project's file that is a link out of it is not read; Claude Code reads its `CLAUDE.md` and asks about its rules (run) |
| `@path` imports | same | [Importing files](configuration.md#importing-files) (`internal/memory/imports_test.go`) |
| `.claude/rules` | same | run (`internal/memory/rules_test.go`) |
| rules with `paths`, also of folders above, `CLAUDE.md` in folders below | same | they load with the first command that names a file they are for; those above after your yes to files from outside ([Scoped instructions](configuration.md#scoped-instructions), `internal/runtime/scoped_test.go`) |
| an organisation's `CLAUDE.md` | same | beside the managed settings ([Project memory](configuration.md#project-memory)) (`internal/config/claude_settings_test.go`) |
| auto memory | partly | index and files as there, but read and saved with the tool `auto_memory`; one file has at most 25 KB; the worktree of a pull request has notes of its own; `autoMemoryDirectory` is the parent of the projects' folders ([Learned notes](configuration.md#learned-notes), `internal/config/memory_move_test.go`) |

## Conversations and checkpoints

| Part | Status | Difference, and proof |
| --- | --- | --- |
| names, picker, branch | same | [Reopening a conversation](tui.md#reopening-a-conversation) (`internal/tui/resume_picker_test.go`) |
| a conversation open in another terminal | same | both say so above the prompt as long as it lasts ([evidence](../evidence/card-477-open-twice/README.md), `internal/tui/two_places_test.go`) |
| sessions that go on in the background | on purpose | all of them do, the daemon runs them |
| rewind | on purpose | also what `bash` and programs changed; on by default (**defaults**, [File snapshots](configuration.md#file-snapshots)) |
| compaction | same | [Context](configuration.md#context-output-cap-prompt-caching-compaction) (`internal/runtime/compact_test.go`) |
| transcript files | on purpose | in OnlyBash's own store; `onlybash session export` |

## Keys and screen

| Key or part | Status | Difference, and proof |
| --- | --- | --- |
| a message sent while a `!` command or `/compact` runs | same | it waits, and all that wait go as one turn; `Ctrl+X` `Ctrl+S` stops a `!` command and sends them, with its output so far (what Claude Code sends of it was not seen). No `Ctrl+B` twice to move a `!` command to the background (`internal/tui/queue_together_test.go`) |
| `!`: `Tab` from earlier lines, the list of paths | same | `internal/tui/shell_complete.go`; `Tab` again shows an older line (run) |
| `Enter`, `Ctrl+J`, `Esc`, `Ctrl+C`, `Ctrl+L`, `Ctrl+G`, `Ctrl+S`, `Ctrl+V`, `Ctrl+B`, `Ctrl+Z`, `Ctrl+X Ctrl+K`, `Ctrl+X Ctrl+S`, `Ctrl+X Enter`, `Shift+Tab`, `Tab`, `↓`, `?`, `!`, `/`, `@` | same | [Interaction](tui.md#interaction), `internal/tui/app.go` (run) |
| `Enter` with the command menu open | same | runs the marked command; none is marked after a typo ([Interaction](tui.md#interaction), `internal/tui/slash_enter_test.go`) |
| `Shift+Enter`, `Option+Enter`, `\` and `Enter` | same | also in tmux with `extended-keys`; not on Windows outside of WSL ([Shift+Enter](tui.md#shiftenter), `internal/tui/keyboard_test.go`) |
| `Ctrl+D` | same | `internal/tui/leave.go` (`internal/tui/leave_test.go`) |
| `Ctrl+R` | same | the dialog of its full screen: a list with a preview, `Ctrl+S` for the scope, words of pasted texts; it opens with this project ([Searching your prompts](tui.md#searching-your-prompts), `internal/tui/history_search_test.go`) |
| `↑` | same | takes back all queued messages, also those that the running turn has not read yet; a command or `!` lines only alone (`internal/tui/queue_takeback_test.go`) |
| the mouse | partly | selecting and copying, the wheel over the conversation and over a list, clicks in the prompt, the menus, questions, lists and `/config`, on a cut result, on a path in an answer or a call (it opens beside the conversation from 110 columns), on the rows of the agent panel, the agent hub, the sliders of `/effort` and `/autocompact` and the diff panel, `ONLYBASH_DISABLE_MOUSE` and `…_CLICKS`; no selecting in the prompt line, no row lit up under the mouse, no `Ctrl+Shift+C` (the terminal does not send it), no click on an address, on a path in a tool's output, nor in a narrower window (`internal/tui/clicks_test.go`, `internal/tui/path_links_test.go`, `internal/tui/selection_test.go`) |
| scrolling | same | `PgUp`, `Ctrl+Home`, `Ctrl+End`, the prompt above the view, `3 new messages`, `scroll:*`; `autoScrollEnabled` (`internal/tui/scrolling_test.go`) |
| title of the terminal | partly | same: made from the first prompt by a small Claude model, shown with a sign for working, waiting and done, `terminalTitleFromRename`, `CLAUDE_CODE_DISABLE_TERMINAL_TITLE`. With other models it is the first words of the prompt, without a request, unless you name one. No new title when a plan is accepted ([Titles](tui.md#titles), `internal/tui/tab_title_test.go`, `internal/server/title_test.go`) |
| status in the terminal (OSC 7501) | same | written to revision 0.4 of the protocol; when the state is `done` or `idle` is not on Claude Code's page ([Notifications](tui.md#notifications), `internal/tui/program_status_test.go`) |
| `showNotificationPreviews` | same | in the settings files, where Claude Code has it in `~/.claude.json`; a project can only turn it off (`internal/tui/notice_preview_test.go`) |
| `Ctrl+O`, `Ctrl+T`, `Alt+P`, `Alt+T`, `Shift+↑` and `Shift+↓`, `Ctrl+X Ctrl+E`, `Ctrl+_`, `Ctrl+Y`, `Alt+Y`, `Alt+D` | same | `internal/tui/prompt_keys_test.go` |
| `Esc Esc` | same | clears a draft, else opens the list of `/rewind` (`internal/tui/rewind_list.go`) (run) |
| `Alt+O` | not for OnlyBash | fast mode |
| `Shift+←` at an empty prompt, `Ctrl+]` | missing | the keys change a selection that the mouse began; a link is opened with the mouse or the terminal's own key |
| `:name:` for emoji | same | [Emoji](tui.md#emoji), about 320 names (`internal/tui/screen_settings_test.go`) |
| transcript view with its keys | same | [Transcript view](tui.md#transcript-view), `internal/tui/prompt_keys_test.go`; says of cut output what is missing (`internal/tui/transcript_left_out_test.go`) |
| vim keys | same | [Vim keys](tui.md#vim-keys) (`internal/tui/vim_test.go`) |
| `keybindings.json` | partly | also in dialogs, `internal/tui/keybindings_test.go`, `internal/tui/small_gaps_test.go`; Attachments, AbovePrompt, Pane and Agents have no counterpart here and are named by `/keybindings` and doctor; a change counts at the next key (`internal/tui/keybindings_fresh_test.go`). `selection:openLink`, `selection:clear`, `diff:previousSource`, `theme:editCustom`, `transcript:toggleShowAll` and `plugin:favorite` are missing |
| status line | partly | no `rate_limits`, which come from a claude.ai subscription, GitLab merge requests or the cause of a cache miss; `total_duration_ms` starts again after `--resume` ([Status line](tui.md#status-line)) |
| screen reader, reduced motion (also as GNOME or macOS asks), colours | same | [Accessibility](tui.md#accessibility) (`internal/tui/screen_reader_test.go`) |
| notifications | same | [Notifications](tui.md#notifications) (`internal/tui/notify_test.go`) |
| pull request in the footer | partly | [Pull requests](tui.md#pull-requests); no GitLab merge requests (`internal/tui/pull_request_test.go`) |
| what the screen says while a request is retried | same, with one difference on purpose: the reason is named from the first attempt, not from the third | `retrying in 8s · attempt 3/10`; for an overloaded server the host to ask (`internal/tui/retry_test.go`) |
| editor extensions | not for OnlyBash | they are Claude Code's own and speak to it alone |

## Input and output of -p

| Part | Status | Difference, and proof |
| --- | --- | --- |
| `text` | same | (run) |
| commands as the prompt | same | `/goal`, `/model`, `/effort`, `/rename`, `/mcp`, `/config`, `/output-style`, `/compact`; `/color` is refused, as nothing shows it; `/effort` is saved ([Slash commands](reference.md#slash-commands), `cmd/onlybash/print_command_test.go`) |
| `system/init` | partly | `tools`, `mcp_servers`, `plugins` and the others for a script (run); `slash_commands` has the commands that work with `-p`, no others; `onlybash_version` in place of `claude_code_version`; no `apiKeySource`; [What a script reads](reference.md#what-a-script-reads-from--p) |
| `assistant` and `user` lines | partly | a `tool_result` has one line about the answer, not the answer; a subagent's task and tool calls, its text only with `--forward-subagent-text`, without its thinking |
| `result` | partly | with `permission_denials`, `modelUsage`, cache tokens and the reason it ended (run); `contextWindow` when it is known, `maxOutputTokens`; `api_error_status`; the message of an error is in `errors`, and in `result` too (`internal/tui/print_lines_test.go`) |
| `total_cost_usd` | on purpose | `null` when the price is not known, as a number would be wrong (run) |
| `system/compact_boundary` | same | also `post_tokens` (`internal/tui/print_lines_test.go`) |
| `system/api_retry`, `system/permission_denied` | partly | (run); also what a subagent was refused, with its `agent_id` (`internal/tui/print_forward_test.go`); no `decision_reason` |
| a rate limit | same | the model stays; `api_retry`, or a line on stderr (`internal/tui/retry_test.go`) |
| "Waiting for API response · will retry in …" | same | after 20 s without data, as `Waiting for the provider`; Claude Code waits 45 s on other routes than Anthropic's (`internal/model/silence_test.go`, `internal/tui/silent_test.go`) |
| "No response from API" | same | a silent provider is asked once more, for `-p` too; a stall in the middle of the text as well, where Claude Code ends the turn. The first wait is 5 minutes on every route (Claude Code: 3 on Anthropic's) and the second as long (Claude Code: 10). `CLAUDE_CODE_RETRY_WATCHDOG`, which goes on asking, is missing (`internal/model/silent_retry_test.go`) |
| an answer that breaks off | differs | Claude Code keeps the blocks that were whole, runs their calls and does not ask again. OnlyBash asks again (up to 4 times), because no call runs before the answer is whole; when that fails it keeps the longest part and says that it may be incomplete, also when the conversation is opened again or exported (`internal/model/broken_stream_test.go`, `internal/runtime/broken_answer_test.go`). A subagent and `-p` do not go on by themselves from the part |
| `stream-json` input | same | text and pictures; a message that cannot be sent has a `result` that says why; after a line that is no JSON the run ends ([What a script sends](reference.md#what-a-script-sends-to--p), `cmd/onlybash/driven_test.go` and run) |
| a run that cannot start | same | JSON output is one `result` with `is_error`; a wrong flag is on stderr alone (`cmd/onlybash/driven_test.go`) |
| the subtype of an API error | differs | `error_during_execution`; Claude Code has `success` with `is_error`. `is_error` is right in both, and scripts for OnlyBash read the subtype |
| background work at the end | partly | background commands are waited for until they end or reach their time limit, and stopped at the budget (`internal/runtime/print_commands_test.go`); `earlier_results`, the line on stderr and the end after 10 minutes are the same (`internal/runtime/loop_test.go`, `internal/runtime/print_wait_test.go`, `internal/tui/print_waiting_test.go`). Not waited for: a watch with `notify_on`, and a self-paced `/loop`, which `-p` does not have; what still runs is named in `background_shells` |

## Gaps in order of use

What each card asks for is with the maintainers; this is the order.

| Card | What |
| --- | --- |
| P22 | mods |
| P23 | `/ide` and `--ide` |
| P96 to P114 | how it feels: mouse, scrolling, `/rewind`, `/resume`, leaving, titles and others of the rows marked *run* |
| P116 to P127 | what reading those pages to the end found: `env`, agent folders and others named above |
| P128 to P131 | the end of a wait and commands with `-p`, a conversation open twice, the line about the cache: done |
| P132 to P140 | what trying the rows under "same" found: built, except the closed list of hosts (P140), which comes next |
| P24 | the rest, for few people |

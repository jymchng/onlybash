# PRD-053: Shell completion and "did you mean" for the CLI

Status: proposed · Wave: 4 · Depends on: 036 (inventory golden) · Enables: —

## Problem

`onlybash` has 23 management commands (`cmd/onlybash/testdata/inventory.golden`),
many with subcommands (`session`, `task`, `agent`, `mcp`, `skills`, `remote`,
`config`, `auth`, `daemon`), dozens of root flags, 21 providers and ids such
as `ses_…`, `tsk_…`, `agt_…`, `sh_…`.

1. **No shell completion.** There is no `completion` command and no script
   in `install.sh` or the packages; `grep completion cmd/onlybash` finds
   only an unrelated comment. Every flag and id is typed or copied by hand.
2. **A mistyped command becomes a prompt.** Only a known command word makes
   an invocation a management command (`managementInvocation`,
   `cmd/onlybash/cli.go:56-74`: `return subcommands[arg] != nil`); anything
   else goes to `launchChat` as a prompt for the root conversation
   (`cli.go:14-17`). `onlybash statsu` or `onlybash sesion list` opens a
   conversation and sends "statsu" to the model — a surprising and billable
   outcome. The top-level `unknown command` branch (`cli.go:52`) is reached
   only through `hoistGlobalFlags` edge cases.
3. **Subcommand typos dump usage.** `mcp` and `skills` print
   `unknown command "lsit"` followed by the whole usage text
   (`cli_mcp.go:114`, `:412`), with no suggestion.

## Goal

Tab completes commands, subcommands, flags, providers, models and ids in
bash, zsh, fish and PowerShell; a near-miss command gets a suggestion instead
of a usage dump or an accidental model call.

## Non-goals

- Replacing the hand-written dispatcher with a CLI framework (the binary
  size budget, PRD-036, and the existing inventory tests argue against it).
- Completing free-text prompts.

## Design

1. **One command table.** Promote the dispatcher's knowledge into a
   declarative table `cmdSpec{name, subcommands, flags (name, takes value,
   value kind), args (kind)}` built from the same `subcommands` map
   (`cli.go:120`) and per-command flag sets. The inventory golden (PRD-036)
   gains the flags so the table cannot drift.
2. **Hidden `__complete` command.** `onlybash __complete <words…>` prints
   candidates, one per line, with an optional tab-separated description,
   and a final `:<directive>` line (no-space, files, dirs) — the protocol
   used by widely deployed Go CLIs. Dynamic kinds:
   - session/task/agent ids and names: read from the daemon if it is already
     running (`daemon.Manager.Status`, 300 ms timeout; never *starts* one);
   - providers and models: from the built-in provider table and
     `availableModels` settings;
   - shell ids: `onlybash session … shells`;
   - MCP server and skill names: from settings files on disk.
3. **`onlybash completion bash|zsh|fish|powershell`** prints a small script
   that calls `__complete`. `install.sh` offers to install it (prints the
   one-line instruction; writes nothing outside `~/.onlybash` without
   asking); `docs/reference.md` documents manual setup.
4. **Did you mean (subcommands).** For an unknown subcommand, compute
   Damerau–Levenshtein distance to the known names; at distance ≤ 2 (or a
   unique prefix) print `onlybash mcp: unknown command "lsit" — did you mean
   "list"?` plus that command's one-line usage, exit 2.
5. **Accidental prompts.** When the *first* positional word is within
   distance 2 of a command name (and is not itself a command), the prompt is
   at most three words, it is not quoted as part of a longer argument, and
   no prompt flag (`-p`, `--print`) is given: on a TTY ask
   `"statsu" looks like the command "status". Run it? [Y/n/p=send as
   prompt]`; off a TTY, exit 2 with the suggestion. Longer prompts
   (`onlybash fix the session bug`) are never questioned.

## Alternatives

- **cobra/urfave-cli.** Free completion but ~1 MB and a full rewrite of the
  dispatcher and its tests.
- **Static completion scripts.** Rot as commands change; no ids.

## Compatibility

No existing command changes. The accidental-prompt check affects only short
prompts whose first word is a near-miss of a command name; `onlybash -p
statsu` still sends it, and on a TTY `p` sends it as a prompt.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S53-1 | `__complete` table tests: `sess` → `session`; `session ` → its subcommands; `--model ` → models; `attach ` → ids from a fake daemon; no daemon → no ids, no daemon started | `cmd/onlybash/cli_complete_test.go` |
| S53-2 | Generated bash/zsh/fish scripts are syntax-checked by the shells when present (`bash -n`, `zsh -n`, `fish -n`; skipped otherwise) | same |
| S53-3 | `mcp lsit` → suggests `list`, exit 2; `skills ad` → suggests `add` | `cmd/onlybash/cli_test.go` |
| S53-4 | `onlybash statsu` and `onlybash sesion list` off a TTY: exit 2 with the suggestion, no model call; `onlybash fix the session bug` launches a conversation as today | same |
| S53-5 | Inventory golden includes flags; adding a flag without updating the table fails | `cmd/onlybash/inventory_test.go` |
| S53-6 | `__complete` returns within 50 ms with no daemon and within 350 ms with one (benchmark) | `cli_complete_test.go` |

## Acceptance

- In a live bash and zsh session, `onlybash at<TAB> <TAB>` completes to
  `attach` and lists session names; capture in `evidence/`.
- Binary growth ≤ 100 KB (`scripts/binary-size.sh --check` passes).

## Rollout

One PR in `cmd/onlybash` (+ `install.sh` message). Document in
`docs/reference.md` and `README.md` (install section).

## Implementation notes (wave 4)

- `cmd/onlybash/cli_complete.go`: `commandWords` table (checked against the
  dispatchers by `TestCommandWordsDispatch`), hidden `__complete`,
  `completion bash|zsh|fish|powershell`, optimal-string-alignment distance,
  `did you mean` for unknown commands and subcommands, and the typo-prompt
  guard.
- The guard's threshold is one edit, or two for words of seven letters or
  more: at two edits, "hello" would be taken for "help".
- Tests: `TestCompleteWords`, `TestCompletionScripts`,
  `TestCommandWordsDispatch`, `TestDidYouMean`, `TestTypoPrompt`; the CLI
  and route inventory goldens gain `__complete`, `completion`,
  `daemonAutoUpgrade` and `POST /v1/runtime/handover`.
- Not done: `install.sh` does not offer to install the script; models,
  MCP server and skill names are not completed yet.

## Implementation notes (P157)

- `--model` completes the models the settings name (`availableModels`,
  `model`, each provider's `model` and `models`; no network discovery, so
  completion answers at once); `--provider` the configured providers
  (built-in table plus the user's); `mcp get|remove|approve|deny|login|logout`
  the configured MCP servers (`config.MCPEntries`, nothing started);
  `goal-max <cmd>` the run ids of a running daemon
  (`TestCompleteModelsAndMCPNames`).
- `install.sh` prints the line that turns completion on for `$SHELL`
  (bash, zsh, fish); it never edits a shell rc file.
- Not done: shell ids and skill names. No CLI command takes either (there
  is no `session … shells` subcommand, and `skills` has only `list` and
  `path`), so there is nothing to complete.

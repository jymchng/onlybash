# What a person who comes from Claude Code misses

Date: 2026-12-23. Compared: Claude Code's public documentation
(`https://code.claude.com/docs/en/`, read that day) and its changelog from
2026-09-23 to 2026-12-23 (2.1.281 to 2.1.357), with OnlyBash `dev` at `01029af`.
The installed Claude Code was not used.

How OnlyBash was checked: **T** the real program in tmux with a stand-in model
that recorded each request; **C** the code. Often: how often a person meets it
(daily, weekly, seldom). Size: S up to a day, M a few days, L more.

Left out: what the user decided against (Read, Edit and Write tools; the
sandbox on by default), hosted services, and what a queued card or an open PR
already does, such as `/clear`, `/export`, vim keys, notifications,
`/code-review`, pictures and saving a rule for the project.

## Missing or different

In order of worth. The first twelve are written as cards.

| # | Claude Code, as documented | OnlyBash today | Often | Size |
| --- | --- | --- | --- | --- |
| 1 | An unknown `/name` answers "Unknown command: /hepl. Did you mean /help?" (errors) | **Different, costs money.** Sent to the model as a prompt. So are `/undo`, `/checkpoint`, `/cost`, `/allowed-tools`, `/continue`, `/fork` and `/bg`, which `docs/reference.md` promises (T) | weekly | S |
| 2 | Permission prompts and questions "wait while you have an unsent message" (changelog, 2.1.339) | **Missing, safety.** The prompt takes the next key: Enter in a half-typed message says Yes, a digit picks a row, also "don't ask again" (C) | weekly in manual mode | S |
| 3 | "CLAUDE.md files can import additional files using `@path/to/import`" (memory) | **Missing, silent.** The line is sent, the file is not (T) | daily, where used | M |
| 4 | CLAUDE.md loads whole, with a warning from 40,000 characters; "Rules without `paths` frontmatter are loaded at launch" (memory) | **Different, silent.** Cut at 16 KiB a file, 48 KiB in all; rules are only listed, `~/.claude/rules` not at all (T) | daily, where used | M |
| 5 | `/effort` saves the level as the default for the model (model-config) | **Different, costs money.** Gone at the next start; `effortLevel` is ignored (T) | weekly | S |
| 6 | `/model` and `/effort` ask first "while the cache is still warm" (prompt-caching) | **Missing, costs money.** Changed at once (effort T, model C) | weekly | S |
| 7 | "Claude Code removes those characters when you press Enter": tags, bidirectional controls, zero-width (interactive-mode) | **Missing, security.** Sent to the model, not visible (T) | seldom | S |
| 8 | `.claude/commands/` "files keep working"; skills load from every folder up to the repository root (skills) | **Missing.** Commands only from plugins; skills only from the start folder (T) | daily, where used | S |
| 9 | "The `` !`<command>` `` syntax runs shell commands before the skill content is sent" (skills) | **Missing.** The model gets the line itself (T) | weekly | M |
| 10 | Tab adds a comment to Yes or No; after No with one "Claude continues working" (permissions) | **Different.** No text is taken and the turn ends (T) | daily in manual mode | S |
| 11 | `cleanupPeriodDays`: old transcripts are deleted, after 30 days by default (settings-reference) | **Built** (card #286), when it is set. Without it nothing is ever deleted: the user's decision, unlike Claude Code's 30 days | seldom | M |
| 11a | `claude purge [path]` deletes the local state of one project (claude-directory) | **Built** (card P24), see [purge.md](purge.md) | seldom, privacy | S |
| 11d | `/import` from Codex, Gemini CLI and Cursor (commands) | **Built** (card #443), see [import.md](import.md) | seldom | M |
| 11b | what bypass mode lets a command do to Claude Code itself (permission-modes) | **On purpose stricter**, see [person-only.md](person-only.md) | safety | S |
| 11c | restrictions for MCP servers, marketplaces, folders, effort and permission rules (settings-reference, managed-mcp, model-config) | **Built** (card P32), see [restrictions.md](restrictions.md) | seldom, organizations | M |
| 12 | SessionStart hooks add context at the start (hooks) | **Missing.** Never runs; the start screen still says it "needs approval", and only `/hooks` says "unsupported" (T) | daily, where used | M |
| 13 | `@file` "includes the content of the file in the conversation" (common-workflows) | **Different.** Only the name is sent (T). Followed in card #287, see [file-mentions.md](file-mentions.md) | daily | M |
| 14 | Esc twice opens a menu of prompts; choose one, then restore code, conversation or both, or summarize from there (checkpointing) | **Different.** Esc twice does nothing; `/rewind` prints a list and wants a number; no summary of a part (T) | weekly | M |
| 15 | Esc twice clears a draft and keeps it for ↑ (interactive-mode) | **Missing.** The draft stays; Ctrl+C does it (T) | weekly | S |
| 16 | Ctrl+_ undoes an edit, Ctrl+Y brings deleted text back (interactive-mode) | **Missing** (T) | weekly | S |
| 17 | `/fork` copies the conversation into a background session "and keep working here" (commands) | **Different.** Documented as `/branch`, which switches to the copy (C) | seldom | M |
| 18 | `/subtask`: a subagent that knows the whole conversation (commands) | **Missing** (C, T) | seldom | M |
| 19 | `/loop 5m prompt` (scheduled-tasks) | Since card P13: [repeating-prompts.md](repeating-prompts.md) | weekly | S |
| 19b | `/ship`, `/steward` (ship-command) | Since card #437: [ship.md](ship.md) | weekly | M |
| 20 | `/cd` moves the session to another folder (permissions) | **Missing** (T) | weekly | M |
| 21 | `respondToBashCommands: false` keeps a `!` command from starting an answer (settings-reference) | Missing then, ignored (T); there since card #460 | seldom | S |
| 22 | `language`, `claudeMdExcludes` (settings-reference) | **Missing.** Ignored (`language` T, the other C). `fallbackModel` works since card 356: [notes](fallback-model.md) | seldom | S |
| 23 | `--append-system-prompt-file`, `--system-prompt-file` (cli-reference) | **Missing** (C) | seldom, scripts | S |
| 24 | Status line input: `cost.total_duration_ms`, `context_window.context_window_size`, `current_usage`, `effort.level`, `transcript_path` and others (statusline) | **Different.** Eight groups of fields; scripts that read the others show blanks (C) | daily, where used | S |
| 25 | "Idle compaction": a conversation over 200,000 tokens is summarized before its one-hour cache expires (settings-reference) | **Missing, costs money**, but only with a one-hour cache, which is not the default with an API key (C) | seldom | M |
| 26 | An AGENTS.md is read only when there is no CLAUDE.md (memory) | **Different.** Both are read (C) | seldom | S |
| 27 | Output styles, `/output-style` (output-styles) | **Missing**, rejected in the [earlier study](../claude-code-features/README.md), issue #39 (T) | seldom | M |
| 28 | The sandbox hides `~/.ssh`, `~/.aws` and other logins by default (sandbox-reference) | **Built** (card P33), see [sandbox-logins.md](sandbox-logins.md) | where the sandbox is on, safety | S |
| 29 | Hosts allowed one by one for sandboxed commands (sandbox-reference) | **Built, partly** (card P33), see [sandbox-hosts.md](sandbox-hosts.md) | where the sandbox is on | M |
| 30 | MCP 2026-07-28, without a handshake (mcp, "MCP client runtimes") | **Built** (card P40), see [mcp-2026-07-28.md](mcp-2026-07-28.md) | servers with only that revision | M |
| 31 | small things of the terminal interface: unanswered questions, long goals, folders after `/cd`, keys in dialogs | **Built, partly** (card #444), see [terminal-small-gaps.md](terminal-small-gaps.md) | weekly | M |

## The same

| What | Checked |
| --- | --- |
| A message sent while a command runs reaches the model in the same turn; Ctrl+X Ctrl+S sends it at once | T |
| `!command` runs in the person's shell and the model answers it | T |
| Ctrl+C clears a draft and ↑ brings it back | T |
| No without a comment ends the turn | T |
| ↑ takes a queued command back; Esc interrupts and the queue goes next | C |
| `/btw`, `/recap`, `/branch`, `/context`, `/copy`, `/plan`, `/rename`, `/resume`, `/statusline` exist under the same names | C |

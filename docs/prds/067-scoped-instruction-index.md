# PRD-067: Scoped instruction index

Status: implemented; since card P28 the files also load when one that they are for is used, and the list has only their names · Wave: 4 · Depends on: 044 (cache-stable prompt), 050 (file listing) · Enables: —

Rests on the [Qoder study](../../research/qoder/README.md) (rules the model
picks by description), compared with the path-triggered rules in the
[Claude Code](../../research/claude-code-features/README.md) and
[Kiro](../../research/kiro/README.md) studies. Finding F13 of
[054](054-other-harnesses-study.md).

## Problem

1. **Instructions below the start directory are invisible.** `memory.Files`
   lists fixed names from the repository root down to the working directory
   (`internal/memory/memory.go:94-118`). Started at the root of a monorepo,
   the model is never told that `services/billing/AGENTS.md` exists.
2. **The only remedy is loading everything.** All instruction text shares
   48 KiB, 16 KiB per file (`memory.go:21-22`), and is sent with every
   request, though most of it concerns folders the task never touches.
3. **There is no place for a rule about some paths.** Projects shared with
   Claude Code may keep `.claude/rules/*.md`; OnlyBash reads
   `.claude/CLAUDE.md` and `.claude/skills` but ignores the rules silently.

## Goal

The model knows which scoped instruction files exist and what they cover, for
one line each, and reads the ones it needs with the shell it already has.

## Non-goals

- Loading a file because a command touched a matching path (see
  Alternatives), or evaluating globs at all.
- A tool for rules, or advice on how to work.
- Enforcement. A rule that must hold belongs in permissions or hooks (058).
- Changing what is loaded in full today.

## Decisions already made

Invisible until used: a project with no such files sends the same bytes as
before. No new modules, no cgo, no prescribed workflow.

## Design

### 1. What is indexed

| Source | Scope shown |
| --- | --- |
| `AGENTS.md`, `CLAUDE.md`, `ONLYBASH.md` in directories **below** the start directory | That directory |
| `.onlybash/rules/**/*.md` and `.claude/rules/**/*.md` in each directory from the repository root to the start directory | `paths` from the frontmatter, else the directory that holds the rules folder |

Files that `memory.Files` already loads are never listed. When one directory
has several names, those with identical content (often a symlink) give one
line. A file that is empty or not regular gives none.

Every rule file is indexed, also one without `paths`. Claude Code loads those
in full at launch; here a rule needed in every task goes in `AGENTS.md`. The
documentation states this difference.

### 2. The line

Optional frontmatter: `description` (string) and `paths` (string or list;
`globs` is accepted as another name). OnlyBash shows `paths` and never matches
them, so any glob dialect works. Without a description the first heading is
used, else the first line of text. Broken frontmatter is treated as absent.

```
## Scoped instructions

These project instruction files are not loaded. Each applies to the paths
shown; read it with bash when working there.

- "services/billing/AGENTS.md" (services/billing/): Billing service
- ".onlybash/rules/migrations.md" (db/migrations/**): Writing SQL migrations
```

Paths are quoted and relative to the workspace, with `../` for rules above it.
Description and globs are cut to 160 bytes each, on one line, with control
characters removed.

The frontmatter parser is `split` in `internal/skills/skills.go:289`. It moves
to `internal/frontmatter`, unless 066 has already moved it.

### 3. Finding the files

`internal/memory/index.go`, called from `config.ProjectMemory`
(`internal/config/memory.go:15`), which already serves the daemon, local runs
and `/memory`. It returns the entries as a new value; `runtime.Config` gains
`MemoryIndex` beside `MemoryFiles` (`internal/runtime/runtime.go:75`).

- In a Git work tree:
  `git -c core.fsmonitor=false ls-files -co --exclude-standard -z` with
  pathspecs for the three names. Ignored files are skipped, so
  `node_modules` normally is too.
- Elsewhere, and without git: the `.gitignore`-aware walk of PRD-050
  (`internal/tui/mention_index.go:87`), moved to `internal/filelist` so both
  packages use one copy, and stopped after 20,000 entries.
- Any path with a `vendor`, `node_modules` or `third_party` component is
  dropped: those files instruct work on someone else's project.
- Rules folders are read directly, because the walk skips dot directories:
  depth 4, at most 200 files each.
- Files open through `os.OpenRoot`, as today, so a link cannot leave the
  project. Only the first 4 KiB is read.
- Discovery gets 500 ms. If it takes longer, the last index for this project
  in this process is used, or none, and the finished result is kept for the
  next run. A slow disk then delays a line but does not make the prompt
  alternate.

### 4. Where it goes

Once per run, at the end of `st.instructions`
(`internal/runtime/loop.go:240-246`), so it is part of the stable prefix of
PRD-044 and changes only when files do. Creating a scoped file during a run
shows in the next one, like any instruction file.

- At most 4 KiB, and at most an eighth of the memory limit. The room is
  reserved only when there are entries, as learned notes do today.
- Order: rules first, then nested files, each by depth and then path, so the
  output is deterministic. When the limit is reached the last line is
  `(37 more not shown; find them with: git ls-files '*AGENTS.md')`, naming a
  command that fits the source.
- Subagents get it as they get instruction files today, from the project and
  not from the parent's transcript.
- `--bare` and runs without local projects have none, as with instruction
  files (`internal/server/executor.go:294`).

Setting `instructionIndex: false` (default `true`, any settings scope) turns
it off.

### 5. `/memory`

`openMemory` (`internal/tui/memory.go:28`) lists the entries under
**Indexed (read on demand)** after the loaded files, with path and scope.
Enter opens the file in the editor, as for the others. Entries beyond the
4 KiB are listed too, marked "not shown to the model".

### Later

A user-level rules folder, Cursor and Qoder rule folders, submodules, and
loading on touch if use shows that models skip lines they should have read.

## Alternatives

- **Load a rule when a matching path is touched** (Claude Code, Kiro). Both
  studies call the matching approximate where `bash` is the file tool: `cd x
  && cat y`, scripts and globs hide the path, and false matches cost context.
  The model knows where it is about to work.
- **Always load nested files.** Uses the 48 KiB on other folders' rules.
- **Express rules as skills.** Skills already work this way and remain
  right for procedures. But nested `AGENTS.md` files exist in repositories
  and are not skills.
- **Leave discovery to the model.** It can run `find`, but has no reason to
  before it breaks a rule it never saw.
- **Off by default.** Then projects that already have these files keep the
  defect, and nobody learns of the setting.

## Compatibility

- Projects without such files: identical prompts.
- Projects with them: up to 4 KiB more in the system prompt, one cold prompt
  cache after the upgrade, and possibly different behaviour, because the model
  now follows rules it did not see before. The release notes say this and
  name the setting.
- When instruction text already fills its limit, the index displaces up to an
  eighth of it, cutting the least specific files first
  (`internal/runtime/tools_memory.go:18`).
- Go API: `ProjectMemory` gains a return value; it has three callers, all
  internal.

## Security

- These files are repository content, trusted exactly as far as the
  `AGENTS.md` beside them that is loaded today. The index adds only quoted
  paths and short cleaned lines, so a crafted name or description cannot start
  a new prompt section.
- `core.fsmonitor=false` matters: a repository's Git configuration can
  otherwise name a program that `ls-files` starts.
- Reading a listed file is an ordinary command under the session's
  permissions and sandbox.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S067-1 | Golden: no scoped files → system prompt byte-identical to before | `runtime/tools_memory_test.go` |
| S067-2 | Nested files below the start directory are listed; loaded ones and those above it are not | `memory/index_test.go` |
| S067-3 | Rules from root and start directory; `paths` as string, inline list and block list; `{a,b}` globs unharmed | same |
| S067-4 | Description, heading and first-line fallbacks; broken frontmatter; empty file; duplicate content | same |
| S067-5 | Ignored, vendored, outside-linked and non-regular files are left out | same |
| S067-6 | Git and walk listings agree on one tree; works without git | same |
| S067-7 | 1,000 files: ≤ 4 KiB, same bytes on every run, correct count of omitted | same |
| S067-8 | A name or description with newlines and `##` stays on one quoted line | same |
| S067-9 | A configured `core.fsmonitor` program does not run | same |
| S067-10 | Timeout returns the previous index, then the new one | same |
| S067-11 | A small input budget: the index keeps within its share and notes still fit | `runtime/tools_memory_test.go` |
| S067-12 | `--bare` and the setting remove it; a delegated run has it | `server/memory_index_test.go` |
| S067-13 | `/memory` lists and opens indexed files | `tui/memory_test.go` |

## Acceptance

- In a fixture monorepo whose `services/billing/AGENTS.md` names a required
  test command, a run started at the root shows the line in its first request,
  and the file's text only after the model reads it.
- Discovery adds under 50 ms per run on a 10,000-file repository
  (benchmark `BenchmarkInstructionIndex`).
- CI passes on the three systems and the binary stays within 19,700,000 B.

## Rollout

One PR: move the two helpers without changing behaviour, add the index, then
`/memory` and documentation ("Project memory" in `docs/configuration.md`).
Check a sample of real tasks in a monorepo before release, and record whether
the model read the right files; that decides the first item under Later.


## Implementation notes

Shipped as designed: `internal/frontmatter` (moved from skills),
`internal/filelist` (moved from the TUI), `internal/memory/index.go`,
`Config.MemoryIndex`, the `instructionIndex` setting and `/memory`.
`BenchmarkInstructionIndex`: about 6 ms per run on 10,000 files.

Deviations:

- `config.InstructionIndex` is a function beside `ProjectMemory`, which keeps
  its signature. The remembered results live in a `memory.Indexer` owned by
  the server (or the TUI), not in package state.
- Nested files under a folder whose name starts with a dot are left out, also
  when git lists them. The walk skips those folders, and they hold tools'
  copies of the project (`.claude/worktrees`).
- The `vendor`, `node_modules` and `third_party` exclusion applies to nested
  files, not to the names of folders inside a rules folder.
- A run that works in a folder of its own (`run --local`,
  `projectWorkspace: false`) is told which directory the paths start from.
- The command in the last line names the kinds of files that are missing, and
  includes untracked ones: `git ls-files -co --exclude-standard '*AGENTS.md'`.
- Identical rule files in one directory's rules folders give one line too
  (`.claude/rules` linked to `.onlybash/rules`). Paths over 512 bytes are left
  out. Files longer than the 4 KiB read count as the same only when they are
  links to one file.
- The frontmatter parser also accepts a list that is not indented, as YAML
  does. This applies to `allowed-tools` in skills as well.
- The `@` file index now also runs git with `core.fsmonitor=false`.

## Changed on 2026-12-24 (card #279)

The owner's later rule is to copy Claude Code's default where behaviour is in
question, so two decisions above no longer hold:

- **A rule without `paths` is loaded at the start**, as Claude Code does, in place of
  its line in the index ("Every rule file is indexed, also one without `paths`").
  `~/.claude/rules` counts too, before the project's files; its rules with `paths` are
  first in the index, with their full path.
- **Files are no longer cut at 16 KiB, nor all of them at 48 KiB.** The last line of a
  39 kB `CLAUDE.md` never reached the model and nobody was told. All instructions
  together now have 200,000 bytes, one file may take what the others leave (files over
  40,000 characters come last), and what is cut or left out is said
  (`instructions.cut`, `/memory`, `/status`). Measured with a 39 kB `CLAUDE.md` and two
  short rules: the system prompt grows from 25,825 to 48,591 bytes, about 5,700 tokens
  in every request at four bytes a token; read from Anthropic's cache they cost as much
  as about 570.
- `instructionIndex: false` still turns off the list, and only the list.

A project without such files, and with files below the old limits, sends the same
bytes as before. Rules are still never matched against commands.

Not done: the check on real tasks in a monorepo before release (see Rollout).

## Changed on 2026-12-29 (card #499): the project is not listed again for each prompt

`git ls-files -co` over the whole project ran after every Enter, before the request: 0.3 s with 50,000 files on a
busy machine, and with 500,000 always the full wait of 500 ms. Now the daemon remembers the folders and the
change time of each. A look asks the disk for these times and reads only the folders that changed; one that
changed less than 2 s before it was read is read again the next time. Git is then asked about the instruction files
that are there, by name, because only it knows which are ignored; without one it is not started. What stands in
the files is read every time, as before.

- Folders named `vendor`, `node_modules`, `third_party` or with a dot in front were left out before and are now
  not even looked at. Ignored folders are, so that a changed `.gitignore` counts at once.
- With more than 20,000 folders, or 200 instruction files, git looks for them in the whole project as before.
- After 10 minutes all folders are read anew, for disks that do not keep these times.

# PRD-059: Workspace snapshots and file rewind

Status: proposed · Wave: 1 · Depends on: — · Enables: the files-changed event listed under "Later" in 058

Research: [Qoder](../../research/qoder/README.md) (scopes, dry run) ·
[Claude Code](../../research/claude-code-features/README.md) (shadow-store probes, retention) ·
[Kiro](../../research/kiro/README.md) (shadow repository in a CLI) ·
[Codex](../../research/codex/README.md) (built a version of this, then removed it)

## Problem

1. **`/rewind` restores the conversation and leaves the files.** `rewindCommand` cuts the transcript
   and says so (`internal/tui/rewind_cmd.go:24-28`, list text at `:93`). The model then forgets edits
   that are still on disk.
2. **Nothing records what a turn changed.** A checkpoint's `WorkspaceRef` is a path to the
   transcript, not a copy of the files (`internal/runtime/loop.go:839`).
3. **Tracking tool calls cannot fix it.** The agent changes files through `bash`. Claude Code
   documents shell edits as a gap in its checkpoints; here the gap would be everything.

## Goal

After any turn, a person can see which files it changed and put them back, without losing their own
edits and without OnlyBash touching the project's git state.

## Non-goals

- A backup. Ignored files, nested repositories and files over the caps are not covered.
- Undoing effects outside the project folder, or proving who wrote a change.
- A tool for the model, or any prompt text. The model is not told about snapshots.

## Design

### 1. The store

New package `internal/snapshot`. One bare repository per project at
`<data>/snapshots/<sha256 of the git top level, or folder, first 16 hex>.git`, mode 0700.

- Every git call uses `--git-dir=<store> --work-tree=<top level>`, with `GIT_CONFIG_GLOBAL` and
  `GIT_CONFIG_SYSTEM` set to the null device and inherited `GIT_*` variables removed. The project's
  config is therefore never read, and its hooks and filters never run.
- Store config: `gc.auto=0`, `core.hooksPath` = null device, `core.autocrlf=false`,
  `core.untrackedCache=true`, `core.looseCompression=1`. `info/attributes` holds
  `* -filter -text -ident -working-tree-encoding`, so blobs are the exact bytes on disk.
- In a git project, `objects/info/alternates` points to `git rev-parse --git-path objects` (correct
  for linked worktrees too). The store is created with the project's object format.
- Trees are kept by refs `refs/onlybash/<session>/<task>/{before,after}`.

### 2. Taking a snapshot

Under a mutex per store:

1. **Seed once:** `read-tree HEAD`, then drop gitlink entries. A project with no commit starts empty.
2. **Refresh:** `update-index -q --refresh`. Without it a seeded index has no file times, and every
   snapshot hashes the whole tree again (§6).
3. **Find changes:** `diff-files -z --name-only`, plus `ls-files -z -o --exclude-standard`, both
   limited to the project folder when it is a subfolder of the repository.
4. **Pass the ignore files the store cannot see:** the project's `info/exclude` and the person's
   `core.excludesFile`, through `--exclude-from`. In a probe, leaving them out copied files that the
   person had ignored privately.
5. **Apply the caps** (§6), then `update-index -z --add --remove --stdin` and `write-tree`.

A nested repository is left out and recorded in `nested[]`. `git add -A` is not used: it fails
outright on a nested repository without a commit.

### 3. When

In `executeTracked`, around `engine.Run` (`internal/server/executor.go:336`), for `depth == 0` tasks
that have a project folder (`projectWorkdir`, `internal/server/worktree.go:31`). *Before* is taken
just before the call. *After* is taken as soon as it returns, on a context that ignores
cancellation, so stopped and failed turns have one. It is written before the task becomes terminal,
so the next turn cannot start in between.

`<data>/sessions/<ses>/snapshots.json` gets one record per turn. It is operational state, never
derived from the transcript:

```json
{"task_id": "tsk_…", "before": "<tree>", "after": "<tree>", "at": "2026-12-22T09:00:00Z",
 "files": 3, "insertions": 42, "deletions": 17,
 "skipped": [{"path": "data.bin", "reason": "too_large"}], "nested": ["vendor/x"], "shared_with": []}
```

- `shared_with` lists other sessions that ran a top-level turn in the same project meanwhile. A
  record with no `after` means the daemon died during the turn.
- `TranscriptEntry` gains an optional `task_id`, set where the prompt is appended
  (`internal/runtime/loop.go:267`), to tie prompt *n* to its record. It is not sent to providers.
- A snapshot that fails never fails the turn. The reason is recorded and shown by `/rewind`.

### 4. Restoring

To go back to before prompt *n*, with dropped turns *n…last*:

1. Refuse with `session_busy` while the session has a running turn, and with `project_busy` while
   another session has one in the same project.
2. Take a **safety snapshot** of the current files. If that fails, stop.
3. Candidates are the paths that differ between `before` and `after` in any dropped turn. Nothing
   else is ever touched.
4. A candidate is a **conflict** when any of these holds:
   - its current content differs from the last `after`;
   - it changed between two dropped turns;
   - its turn has `shared_with` entries, or no `after` (the safety tree then stands in for it);
   - it is in `skipped[]`, or its old blob is missing from the store. These two cannot be forced.
5. With conflicts and no choice made, nothing is written and the answer lists them. The person then
   picks `skip` (restore the rest) or `force`.
6. Write through `os.Root` on the project folder, so a symlinked parent cannot lead outside. Each
   file goes to a temporary name and is renamed. Mode and symlinks are restored. Files the turns
   created are deleted, then directories left empty that were absent from the old tree.
7. Report `restored`, `deleted`, `skipped` and `failed`. One failure does not stop the others.

The safety tree is the session's `undo` record. `/rewind undo` runs the same steps towards it, for
files only. The project's `.git`, index, refs and `HEAD` are never written.

### 5. Surfaces

| Surface | Behaviour |
| --- | --- |
| `/rewind` | The list as today, plus `3 files +42 -17` for prompts with a snapshot |
| `/rewind n` | Conversation only, as today. If files changed since, one line names `/rewind n both` |
| `/rewind n files`, `/rewind n both` | Shows the dry run and any conflicts; Enter applies, Esc leaves |
| `/rewind undo` | Puts back the files the last restore replaced |
| `GET /v1/sessions/{id}/rewind` | Prompts with task ID, counts, `can_restore_files`, `reason` |
| `POST /v1/sessions/{id}/rewind` | `{task_id, scope: conversation\|files\|both, dry_run, on_conflict: refuse\|skip\|force}`; 409 `rewind_conflict` lists paths |

With `both`, files go first; if they are refused the transcript is not cut. Prompt 1 still opens a new
session. Prompts from before `/branch`, `/compact` or this version offer the conversation only.

### 6. Bounds

Measured 2026-12-22 on generated trees (about 6 KB a file), git 2.47.3, 4 cores, warm page cache,
since deleted. Mostly single runs: read them as orders of magnitude.

| Case | 50,000 files | 100,000 files |
| --- | --- | --- |
| First snapshot, git project, steps above | 1.0 s, 5 MB store | 1.9 s, 9 MB store |
| Nothing changed | 74-196 ms | 179-215 ms |
| 100 files changed | 239 ms | 258 ms |
| 1,000 files changed | 765 ms | 687 ms |
| Nothing changed, refresh step left out | 735-771 ms | 1.5-2.0 s |
| First snapshot, folder without git | 8.6 s, 342 MB store | not measured |
| `git gc` of that 342 MB store | 14.4 s | not measured |

10,000 new files (107 MB) took 3.3 s to store. Restoring 1,000 files with git's own checkout took
93 ms. Not measured: the Go writer in §4, cold caches, network disks, macOS, Windows.

| Bound | Value | When exceeded |
| --- | --- | --- |
| Files in the project | 100,000 | no snapshot |
| One changed or new file | 10 MB | listed in `skipped[]` |
| New content in one snapshot | 10,000 files or 100 MB | no snapshot |
| Time for one snapshot | 5 s | git is killed, the turn goes on, and the project is off until the daemon restarts |
| Turns kept per session | 100 | oldest refs dropped |
| Store size | 1 GB | oldest sessions' refs dropped, then gc |

A folder without git passes only when small, which is intended: nothing keeps `node_modules` out.
`git gc` runs only while the daemon is idle. Deleting a session drops its refs; an empty store is removed.

### 7. Off

`"fileSnapshots": false`, or `CLAUDE_CODE_DISABLE_FILE_CHECKPOINTING=1` (listed as unsupported today,
`docs/env-vars.md:250`), or Claude Code's `fileCheckpointingEnabled: false` when `fileSnapshots` is
absent. Also off without git, and for `/`, the home folder and any folder that contains the data
directory. `/rewind` then works as today and gives the reason in one line.

**Default: on**, since a snapshot cannot be taken after the fact. Until `/rewind` is used it costs only
the time and disk space above.

## Alternatives

- **Commits or stashes in the project**, or **recording edits by tool call.** The first touches the
  person's refs and index; the second has no edit tool to record (Problem 3).
- **Copy the project's index as the seed.** Faster (58 ms), but inherits assume-unchanged flags.
- **No alternates.** Safe from the project's gc, at 8.6 s and 342 MB on the large tree.
- **Restore files by default**, as Qoder does. Would change `/rewind n`.
- **Not building it.** Codex removed its version; the reason was not found. This one can be turned off.

## Compatibility

- `/rewind n`, `PUT …/transcript` and existing sessions behave as before; new fields are additive.
- An older binary ignores the store and the records. No new module is needed.

## Security

- The store holds copies of project files, including untracked files that are not ignored, such as a
  forgotten `.env`. It is mode 0700, local, and removed with its sessions. The docs say this.
- Project-controlled filters, hooks and config never run (§1). Paths go through NUL-separated stdin,
  never a shell.
- **Borrowed objects can disappear.** Unchanged files live in the project's object store. In a
  probe, `git prune` there made a borrowed blob unreadable. Restore checks every blob first and
  reports missing ones as conflicts. If `write-tree` fails, the index is reseeded once.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S59-1 | Snapshots leave the project's index, refs, `HEAD` and config byte-identical | `internal/snapshot/snapshot_test.go` |
| S59-2 | CRLF, a clean filter, symlink, executable bit, newline and leading `:` in names round-trip | same |
| S59-3 | `.gitignore`, `info/exclude` and `core.excludesFile` are respected; a subfolder project stays inside it | same |
| S59-4 | Nested repositories with and without commits are reported, never captured or changed | same |
| S59-5 | An unchanged snapshot hashes no file; each bound records its reason; a timeout leaves no `index.lock` | same |
| S59-6 | A person's edit after the turn, and one between turns, conflict; `skip` and `force` do as named | `internal/snapshot/restore_test.go` |
| S59-7 | Restore then undo returns the same tree; created files are deleted, pre-existing directories stay | same |
| S59-8 | A parent replaced by a symlink to outside is refused; a pruned blob is reported | same |
| S59-9 | Completed, failed and cancelled turns have `before` and `after`; subagents have none | `internal/server/executor_test.go` |
| S59-10 | Two sessions in one project mark each other in `shared_with`; restore while busy is 409 | `internal/server/rewind_test.go` |
| S59-11 | `both` with a conflict leaves the transcript uncut; deleting the session drops its refs | same |
| S59-12 | `/rewind n` is unchanged; `both` previews first; with git missing the reason is shown | `internal/tui/rewind_test.go` |

## Acceptance

- A turn that edits, creates and deletes files through `bash` is undone by `/rewind n both`, and
  `/rewind undo` brings the edits back.
- A file the person edited after the turn is never overwritten without `force`.
- On a generated 50,000-file git project, an unchanged snapshot takes under 500 ms.
- With `fileSnapshots: false`, no snapshot process starts and nothing is written under `snapshots/`.
- `go test -race ./internal/snapshot ./internal/server ./internal/tui` passes offline.

## Rollout

One PR in three commits: the package; the executor hook, records and API; `/rewind`, settings, docs.

**Later:** a diff view per turn; restoring single files; a files-changed event; nested repositories.

# PRD-050: A file mention index that finds every file

Status: proposed · Wave: 3 · Depends on: — · Enables: —

## Problem

Typing `@` offers agents, repositories, MCP servers and files
(`internal/tui/mention.go:31-118`). The file list is built once at start-up
(`loadMentionSources`, `mention.go:192-215`) by `workspaceFiles(workspace,
200)` (`mention.go:335-362`):

1. **Only the first 200 files.** The walk is lexical and stops at 200. In
   this repository the 200th file is
   `evidence/133-interrupted-what-next.txt` (measured with the same walk
   rules): no file under `internal/`, `scripts/`, `test/` or `website/` can be
   mentioned at all. Any real project hits the cap.
2. **`.gitignore` is ignored.** Only dot-directories, `node_modules` and
   `vendor` are skipped, so build outputs (`bin/`, `dist/`, `target/`,
   `__pycache__`) fill the 200 slots first.
3. **Never refreshed.** Files created during the session (often by the agent
   itself) never appear until restart.
4. **Substring matching, fixed order.** `strings.Contains` on the lowercased
   path (`mention.go:40-42`), results in lexical order with agents, repos and
   MCP servers always first. `@app` lists every path containing "app" in
   alphabetical order, not `internal/tui/app.go` first. Directories cannot be
   mentioned.
5. **`--add-dir` folders** are scanned for repositories
   (`workspaceRepos`) but not for files.

## Goal

Any non-ignored file or directory in the workspace and added folders can be
mentioned within a few keystrokes, ranked so the intended path is usually
first, with no UI stall on large trees.

## Non-goals

- Content search (that is ctrl+f in the transcript, or the model's tools).
- A daemon-side index shared across clients (the TUI runs where the files
  are; a remote attach keeps today's behaviour, see Compatibility).
- Changing what a mention inserts (`@path`). Since card #287 a path with
  spaces is inserted in quotes, and the file goes along with the prompt
  (docs/tui.md, "Files in a prompt").

## Design

1. **Index source.** In a git work tree, list files with
   `git ls-files -co --exclude-standard -z` (tracked + untracked, honouring
   `.gitignore`, `.git/info/exclude` and global excludes) — fast even on
   100k-file repositories. Outside git, walk with a small gitignore matcher
   (root `.gitignore` + nested ones, the common pattern subset:
   globs, `**`, negation, directory suffix) and the existing default skips.
   Directories are derived from file paths and indexed with a trailing `/`.
2. **Bounds.** Cap at `ONLYBASH_MENTION_MAX_FILES` (default 100,000 paths);
   past the cap, keep indexing shallower paths first and show
   `(index truncated at 100k)` in the menu footer.
3. **Off the UI goroutine, incrementally.** The index is built in a
   `tea.Cmd` and delivered in batches (every 5,000 paths or 50 ms) so the
   menu works immediately with what is known. It is rebuilt when the menu
   opens and the index is older than 10 s, and after each turn that ran a
   `write`/`edit`/`bash` tool (cheap with `git ls-files`), never more than
   once per 2 s.
4. **Fuzzy ranking.** A subsequence matcher scored like common fuzzy finders:
   bonus for matches at path-segment starts (`/`, `_`, `-`, `.`), for
   consecutive characters, for matches in the base name, and for shorter
   paths; case-insensitive unless the query has an upper-case letter. A query
   containing `/` matches against the full path, otherwise the base name is
   preferred. Results are the top 50 by score; ties broken by path length,
   then lexically.
5. **Mixed kinds.** Agents, repositories and MCP servers are scored by the
   same matcher and merged into one ranked list (an exact name match still
   wins), instead of always preceding files.
6. **Performance.** Matching runs on each keystroke against up to 100k paths;
   pre-lowercased paths and a byte-level matcher keep it under the frame
   budget; when the query extends the previous one, only the previous
   candidates are re-scored.

## Alternatives

- **Raise the cap to 10,000 and keep substring matching.** Still misses
  large trees, still ranks badly.
- **Shell out to `fd`/`fzf`.** Not installed everywhere; the matcher is a few
  hundred lines of Go.

## Compatibility

Same insertion format, same menu shape (two columns, 8 rows,
`mentionMenu`). Remote attach (PRD-015) — where the workspace is on another
machine — keeps today's behaviour (no local index for a remote path).

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S50-1 | In a temp git repo with 5,000 files and an ignored `bin/`: every tracked file is indexed, nothing under `bin/` is | `internal/tui/mention_index_test.go` |
| S50-2 | Non-git tree with nested `.gitignore` and negation: matcher agrees with `git check-ignore` on 200 cases | same |
| S50-3 | Ranking table: `app` → `internal/tui/app.go` before `assets/app-icon.png`; `tui/app` → `internal/tui/app.go` first; `AGENTS` (upper) is case-sensitive | same |
| S50-4 | A file created by a `write` tool appears in the menu after the turn ends | same |
| S50-5 | 100k paths: one keystroke's match ≤ 8 ms (`BenchmarkMentionMatch100k`) | same |
| S50-6 | Directories are offered as `@internal/tui/` | same |
| S50-7 | Menu usable while indexing: first batch arrives before the full walk ends | same |

## Acceptance

- In this repository, typing `@app.go` lists `internal/tui/app.go` in the
  first three rows (today: not offered).
- S50-5 budget met; index build of a 100k-file git repository ≤ 1 s.
- `go test -race ./internal/tui` passes.

## Rollout

One PR in `internal/tui` (new `mention_index.go`, `fuzzy.go`). Document
ranking, directories and `ONLYBASH_MENTION_MAX_FILES` in `docs/tui.md` and
`docs/env-vars.md`.

## Implementation notes (wave 3)

- `workspaceFiles` (`internal/tui/mention_index.go`) lists `git ls-files -co
  --exclude-standard -z`, or walks honouring `.gitignore` (globs, `**`,
  anchors, `dir/`, `!`), adds the folders, and keeps up to
  `ONLYBASH_MENTION_MAX_FILES` (100,000), shallow first. The old cap was 200
  files from a plain walk.
- `fuzzyScore` ranks base-name, word-start and run matches; an
  allocation-free subsequence check rejects most paths; the last filter's
  rows are cached. `BenchmarkMentionTargets50k`: 30 ms → 18 ms uncached, ≈4 ms
  for a repeated filter.
- Tests: `TestWorkspaceFilesGit`, `TestWorkspaceFilesWalkIgnores`,
  `TestFuzzyMentionRanking`.

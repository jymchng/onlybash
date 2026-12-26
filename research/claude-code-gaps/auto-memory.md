# Auto memory: an index and a file for each note

Read on 2026-12-25 from the public pages `memory`, `errors`, `settings-reference` and `changelog` (card #430).

- **Folder:** one for each git repository, shared by all its worktrees and subfolders; outside git the project root.
  `MEMORY.md` is the index, one line for each note; the notes are files beside it, such as `feedback_testing.md`.
- **Header of a note:** `type` is `user`, `feedback`, `project` or `reference`; `modified` is the time of the write, ISO 8601.
- **At the start:** the first 200 lines or 25 KB of `MEMORY.md`, whichever comes first. Notes are read when needed.
- **Near a limit** Claude is reminded to shorten the index. **Over it** the write succeeds and Claude gets an error
  that asks for a rewrite, in the example to under 140 lines. Frontmatter and HTML comments do not count there (here they do).
- **The person** hears of it at the start and in `/status` (2.1.353 and later).
- **Trust:** the index is no longer presented as instructions to follow exactly. Notes that Claude has not read, and lines
  that another session added, are not overwritten.
- **`/memory`** opens the files and switches auto memory. Deleting a note there is ours (card #430).
- Not documented: what happens with folders of worktrees from before the notes were shared. Ours: moved as they are.

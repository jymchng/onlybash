# Claude Code session storage

Observed on this machine (Claude Code 2.1.336, `~/.claude`, 2026-12-21).
The point for OnlyBash: Claude Code keeps **one append-only JSONL file per
session**, in a directory named after the project, and everything else about
that session beside it. There is no single global transcript database.

## Layout

```text
~/.claude/
  projects/
    -root-ai-skills/                      # cwd, "/" -> "-"
      84d4bf79-f889-40ca-a7f2-1b1ca33e2c39.jsonl   # the session transcript
      84d4bf79-f889-40ca-a7f2-1b1ca33e2c39/        # the same session's extras
        custom-title.json                          # {"customTitle":…,"by":…,"at":…}
        subagents/
          agent-a7acf1fd3bddca931.jsonl            # one file per subagent
          agent-a7acf1fd3bddca931.meta.json        # type, description, model, depth
      memory/                                      # project memory
  todos/<session-uuid>/…                           # per-session todo state
  file-history/<session-uuid>/…                    # per-session edited-file backups
  session-env/<session-uuid>                       # per-session environment
  shell-snapshots/snapshot-bash-…sh                # shared shell snapshots
  history.jsonl                                   # global prompt history (display, sessionId)
```

Sizes on this machine: `projects/` 1.2 GB, `jobs/` 1.3 GB, `file-history/`
3.3 MB. A session directory is a unit you can copy, archive or delete.

## The transcript format

One JSON object per line, append-only. A user entry (trimmed):

```json
{"parentUuid":null,"isSidechain":true,"promptId":"…","agentId":"a7ac…","type":"user",
 "message":{"role":"user","content":"Calculate 17 plus 25. Report only the answer."},
 "rowSource":"recorded","uuid":"4553…","timestamp":"2026-12-06T17:03:42.494Z",
 "userType":"external","entrypoint":"sdk-cli","cwd":"/root/…","sessionId":"c8bb…",
 "version":"2.1.336","gitBranch":"main"}
```

Entries carry `uuid` and `parentUuid` (the conversation is a linked list in a
flat file), `sessionId`, `timestamp`, `type` (`user`, `assistant`,
`attachment`, …) and the message or attachment payload. Subagent entries set
`agentId` and `isSidechain`.

## Lessons for OnlyBash

1. **Per session, not per daemon.** One file per session under
   `~/.onlybash/sessions/<sessionID>/` mirrors the transcript that already
   lives in `memory/transcript.json` there.
2. **Store records, not every streamed frame.** Claude Code's transcript is
   message-level; token deltas are a live display concern, not history. A
   bounded tail of stream frames is enough to repaint a reconnecting client.
3. **Subagent work sits beside its parent session**, in its own file/dir
   (`subagents/agent-*.jsonl`), so a session and everything it spawned can be
   archived together. OnlyBash already nests tasks under sessions.
4. **JSONL is self-describing and crash-safe**: an append either wrote a
   complete line or it did not; a damaged tail can be dropped without losing
   the file. No migration is needed to add a field.
5. **Deletion is per session**: removing a session directory removes its
   transcript, history, todos and env together. OnlyBash's `PurgeSession`
   already has that shape; the event log should join it.

The implementation of PRD-029 in this repository follows 1, 2 and 5: a
per-session event log with a bounded tail of stream frames.

## The session picker (docs read 2026-12-23)

From [Manage sessions](https://code.claude.com/docs/en/sessions.md):

- `/resume` and `claude --resume` open the same picker. Any printable
  character except space, `j` and `k` starts the search; esc leaves the search,
  then the picker. Space previews, ctrl+r renames.
- Scope: the current worktree; ctrl+w all worktrees, ctrl+a all projects,
  ctrl+b the current git branch.
- A row is labelled with the name, else the generated title, a summary, or a
  prompt.
- `claude --resume <name>` without one exact match opens the picker with the
  name as the search; `/resume <name>` reports an error instead.
- The page does not say whether the search covers messages or where a match is
  shown.

OnlyBash's picker follows this for opening, typing and esc, and searches the
messages too (PRD-077).

## Permission mode of a resumed session (read 2026-12-23)

From the public documentation, [Permission mode on
resume](https://code.claude.com/docs/en/sessions.md#permission-mode-on-resume):

* `--continue`, `--resume <id>`, or a name that matches one session: the mode
  the session was in. `bypassPermissions` becomes the mode a new session would
  start in. Manual becomes `defaultMode` when a settings file sets one.
* From the picker: the mode of a new session; only plan mode is restored.
* `/resume` in a session: the current session's mode; only plan is restored.
* `claude -p`: the mode of a new run; plan under conditions.
* A background session that still runs keeps its mode, and so does one whose
  process the supervisor restarts
  ([agent view](https://code.claude.com/docs/en/agent-view.md#permission-mode-model-and-effort)).

OnlyBash does the same with one exception (card #262): where a rule would give
a conversation a wider mode than its own, it keeps its own. So manual stays
manual under a wider `defaultMode`, and accept edits stays accept edits when
`/resume` is typed in a terminal in bypass mode.

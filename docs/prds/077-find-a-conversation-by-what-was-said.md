# PRD-077: Find a conversation by what was said in it

Status: built with this PRD (card #165) · Wave: — · Depends on: — · Enables: —

Research: [054, row 5](054-other-harnesses-study.md);
Claude Code [Manage sessions](https://code.claude.com/docs/en/sessions.md)
(read 2026-12-23).

## Problem

`onlybash --resume` lists the project's conversations and filters them by
title, session ID and the newest prompt. `/resume` prints a numbered list and
takes a number, an ID or the exact title. Someone who remembers a sentence of
an answer, or an earlier prompt, cannot find the conversation with it.

## What Claude Code does

- `/resume` and `claude --resume` open the same picker. Any printable
  character starts a search that filters the list; esc leaves the search, then
  the picker.
- It shows the project's sessions; ctrl+a widens to all projects, ctrl+w to
  all worktrees, ctrl+b narrows to the git branch.
- `claude --resume <name>` with no exact match opens the picker with the name
  as the search. `/resume <name>` then reports an error.
- Space previews a session. The page does not say that the search covers
  messages, and says nothing about where a match is shown.

## Goal

Typing in the picker also finds conversations by any prompt or answer that is
still in them, and shows the line that matched.

## Non-goals

- An index, ranking, regular expressions or fuzzy matching.
- Tool calls and tool output: they are most of a transcript and would bury
  what people said.
- Other projects: the picker lists this project today, and stays so. It now
  says so.
- A preview, rename or archive in the picker.

## Design

### 1. What is searched

The text of each `user` and `assistant` entry in the stored transcript
(`sessions/<id>/memory/transcript.json`): what a person sees when the
conversation is opened again. The query is one phrase, found inside one line,
upper and lower case alike. A compaction replaces the earlier messages by its
summary, so the summary is searched and the replaced messages are not.

### 2. Order

1. Conversations whose title or ID has the phrase, newest first, at once.
2. Those whose newest prompt has it (the client has these too), at once.
3. Those found in the transcripts, newest first, added below as they are
   found. Rows never move, so the selection stays where it was.

One line is shown per conversation, the first that matches, under its title:
`you:` or `agent:`, then the text around the match.

### 3. Where the reading happens

On the server, which has the files. The client names the sessions, so the
scope is the list it shows:

`POST /v1/sessions/search` `{"query": "…", "session_ids": ["…", …]}` answers
with one JSON object per line, sent as it is known:

| Line | Meaning |
| --- | --- |
| `{"session_id","role","text"}` | the first matching line, at most 240 characters around the match |
| `{"session_id","problem":"unreadable"}` | the file cannot be read or is damaged |
| `{"session_id","problem":"missing"}` | this server has no transcript of it |
| `{"searched":120}` | progress, about ten times a second |
| `{"done":true,"searched":1000,"bytes":…}` | the end; without it the answer was cut off |

Closing the request stops the reading within one 256 KB block.

It reads files only, so it is the same with the in-memory store, with
PostgreSQL and through `--server` to another machine. When several servers
share a PostgreSQL store, a transcript that lies on another one is `missing`,
and the picker counts those. A server from before this PRD answers 404 or 405;
the picker says that only titles and newest prompts were searched.

### 4. Reading fast without an index

Each file is first read as raw bytes in blocks of 256 KB, looking for the
longest part of the phrase that the transcript holds as it is (letters of any
script, digits, spaces and most punctuation). Only a file that has it is
decoded, entry by entry, up to the first match. A phrase that is not ASCII
also decodes files in which another program escaped such characters. Memory
follows the largest entry, not the file.

### 5. The picker

`/resume` opens the same picker as `--resume`; `/resume <text>` that is no
number, ID or title opens it with the text as the search. A search starts
150 ms after the last key. Typing stops the running one. Esc stops a running
search; otherwise it closes the picker. Ctrl+c always closes.

| State | Text |
| --- | --- |
| no conversations | `No other conversations in this project.` / `no conversations in <folder>` |
| searching | `Searching messages… 120 of 1000` |
| nothing found | `No conversation has "…" in its title or messages.` |
| stopped | `Search stopped at 120 of 1000. Type to search again.` |
| damaged file | `2 conversations could not be read.` |
| not on this server | `3 conversations have no messages on this server.` |
| older server | `This server is too old to search messages: only titles and newest prompts were searched.` |
| failed | `The search failed. <reason and what to do>`; `ctrl+r` searches again |

On a narrow terminal the session ID, then the age, leave the row first; every
line is cut to the width.

### 6. Safety

Transcripts hold text from models and files. Titles, prompts and matching
lines lose escape sequences, control characters and invisible formatting
(such as right-to-left overrides) before they are drawn.

## Acceptance

- S77-1 A phrase from any prompt or answer finds its conversation and shows
  the line; a phrase that is only in tool output does not.
- S77-2 Title matches come first; the rest newest first, while the search runs.
- S77-3 Typing, esc and closing stop the reading.
- S77-4 Every state above has its text, and fits 30 columns.
- S77-5 A session ID cannot reach outside the sessions folder.
- S77-6 No control sequence from a transcript reaches the terminal.
- S77-7 Measured with 1,000 conversations and 1 GB.

## Measured (S77-7)

1,000 generated transcripts, 991 MB, nine tenths of it tool output, through
the HTTP route on Linux. The host takes much of this machine's processor time,
so the wall times are rough; ranges are over the repeated runs.

| Phrase | Files read | Read | CPU | Wall |
| --- | --- | --- | --- | --- |
| in the oldest conversation only, files not in memory | 1,000 | 992 MB | 1.2 s | 17 s |
| in the oldest conversation only | 1,000 | 992 MB | 0.7-0.9 s | 2.9-4.8 s |
| nowhere | 1,000 | 991 MB | 1.0-1.1 s | 4.7-6.1 s |
| Japanese, in the oldest only | 1,000 | 992 MB | 1.3-1.4 s | 6.6-7.6 s |
| in every conversation | 1,000 | 251 MB | 0.2-0.3 s | 0.8 s, the first after 0.02-0.09 s |
| only in tool output of every tenth | 1,000 | 1,016 MB | 1.2-1.3 s | 6.7-7.1 s |

Stopped after 200 ms, a search had read 48 MB and then read at most one more
block of 256 KB. The heap stayed under 40 MB, server and client together.
Decoding each file instead of looking at its bytes first took 50 to 82 s.

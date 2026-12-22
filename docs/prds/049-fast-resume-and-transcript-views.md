# PRD-049: Fast resume, attach and transcript views

Status: proposed · Wave: 3 · Depends on: 001, 040 · Enables: —

## Problem

Opening an existing conversation — `onlybash --resume`, `onlybash attach`,
the hub's Enter, or viewing a finished agent — pays for the whole transcript
several times before anything is drawn, and some views keep paying per
frame.

1. **The server decodes and re-encodes the file.** `getTranscript` reads
   `transcript.json`, unmarshals it into `map[string]any` and marshals it
   back (`internal/api/routes_sessions.go:365-391`). For a multi-megabyte
   transcript that is two full generic JSON passes on the daemon just to
   return the same bytes.
2. **The client decodes generically and copies.** `loadResume` decodes into
   `map[string]any`, then copies every entry into a new
   `[]map[string]any` (`cmd/onlybash/cli_resume.go:83-95`).
3. **Everything is rendered before the first frame.** `tui.New` calls
   `renderTranscriptEntries` over all entries synchronously
   (`internal/tui/app.go:323-326`), on the path to the first `View`. Each
   entry is markdown-rendered and wrapped; tool results are re-parsed from
   their JSON content (`agents_view.go:212-230`). Time-to-first-frame grows
   linearly with history; a person resuming a day-long session waits on a
   blank terminal.
4. **The transcript view re-renders per frame.** When an agent is viewed
   from its saved transcript (no live replay), `agentViewSpaced` →
   `agentViewBody` → `renderTranscriptEntries` runs on every `View`
   (`internal/tui/agents_view.go:130-138`, `:183-185`). The main
   conversation has a block cache (PRD-001/040); this path does not. While
   the viewed agent is live the spinner animation redraws it several times a
   second.
5. **Hub open and goal-flow views** reuse the same renderer at
   `app.go:1459` and `:1482`, so the same costs recur on each switch.

## Goal

The first frame of any conversation view appears in bounded time regardless
of history length, and redraws cost O(visible change), not O(history).

## Non-goals

- Changing the transcript file format or what is shown.
- Server-side rendering.
- Pagination of the *model's* context (unrelated to display).

## Design

1. **Serve the bytes.** `getTranscript` validates with `json.Valid` (a
   scan with no allocation, so a corrupt file still gets today's 400) and
   streams the file with `http.ServeContent`-style headers (`ETag` = size +
   mtime, `If-None-Match` → 304). No decode/encode.
2. **Tail and range queries.** `GET …/transcript?tail=N` returns the last N
   entries plus `{"total": T, "offset": T-N}`; `?offset=O&limit=L` returns a
   window. Implemented with a streaming `json.Decoder` over the `entries`
   array that keeps a ring of the last N raw messages (`json.RawMessage`),
   so memory is O(N), not O(file). Without parameters the response is
   unchanged.
3. **Typed client decode.** `client.TranscriptEntries(ctx, id, q)` decodes
   into a typed `[]TranscriptEntry` (role, content, tool calls, name,
   timestamp; the same fields `renderTranscriptEntries` reads), replacing
   `map[string]any` on the resume path. The TUI renderer accepts the typed
   entries (a thin adapter keeps the map form for the existing callers until
   they migrate).
4. **Tail-first render.** Resume and attach fetch `tail=200` and render only
   those before the first frame, then fetch older windows in a `tea.Cmd` and
   prepend them as cached blocks (`renderCache`, PRD-001/040) when the
   person scrolls within one screen of the top, or in the background when
   idle. A dim row `… N earlier messages (loading)` marks the boundary until
   it is filled. ctrl+f search (PRD-034) triggers loading the rest before
   searching.
5. **Cache the transcript view.** `agentViewBody`'s transcript path keeps a
   per-view `(entries len, width) → rendered string` cache in the `view`
   struct, so a redraw with no new entries and the same width is a string
   reuse; new entries are rendered and appended.

## Alternatives

- **Render asynchronously in one go.** Faster first frame but still a long
  wait before scroll-back works, and memory for the full render up front.
- **Store a rendered cache on disk.** Rendering depends on width and theme;
  invalidation outweighs the benefit.

## Compatibility

`GET …/transcript` without parameters returns the same JSON (byte-for-byte
the file content rather than a re-encoding: key order and whitespace may
differ from today's re-marshalled output, but the document is equal).
New parameters are ignored by older servers; the client falls back to
rendering all entries it received.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S49-1 | `getTranscript` returns the file bytes; `ETag`/304 works; malformed file still reports 400 | `internal/api/routes_sessions_test.go` |
| S49-2 | `tail=N` and `offset/limit` return the exact entries of a 10k-entry file with O(N) allocations (benchmark) | same |
| S49-3 | Resume of a 5,000-entry session: first `View` after `New` contains the last messages and the "earlier messages" row; scrolling to the top loads and renders the rest in order | `internal/tui/resume_test.go` |
| S49-4 | Full render after loading equals today's `renderTranscriptEntries` output (golden) | same |
| S49-5 | Viewing a saved agent transcript: 100 redraws with no new entries render once (counter) | `internal/tui/agents_view_test.go` |
| S49-6 | Older server (no `tail` support): resume renders everything as today | `internal/tui/resume_test.go` |

## Acceptance

- `BenchmarkResumeFirstFrame` (5,000 entries, mixed tools): `New` + first
  `View` ≤ 150 ms and ≤ 10 % of today's time on the same machine.
- `BenchmarkGetTranscript` (10 MB file): ≥ 5× faster, ≥ 10× fewer bytes
  allocated.
- Live tmux capture of resuming a long session in `evidence/`.

## Rollout

One PR for the server and client (1–3), one for the TUI (4–5). Document the
query parameters and `ETag` in `docs/api.md`; the loading row in
`docs/tui.md`.

## Implementation notes (wave 3)

- Server: the plain GET sends the stored bytes after `json.Valid` with an
  `ETag` and 304; `?tail=` keeps a circular ring of raw entries, `?offset=&limit=`
  a window (`TestTranscriptBytesAndETag`, `TestTranscriptWindows`).
- Client: `TranscriptTail`; an older server's full answer is normalised to
  `offset 0`.
- Resume (`--resume`/`--continue` and `/resume`) fetches the newest 200, draws
  them under `… N earlier messages (loading)`, and after the first frame
  fetches the whole transcript and swaps it in place (`TestTailFirstResume`,
  `TestResumeWithoutEarlier`). `--fork-session` and `--bg` copies still fetch
  every entry before copying. `attach --logs` asks for the last 100 only.
- Agent transcript view: rendered once per (entries, width)
  (`TestAgentTranscriptRenderCached`).
- Differences: the earlier entries load in one background fetch rather than
  window by window on scroll, and the renderer still takes `map[string]any`
  (no typed decode); both keep the change small, and the first frame no
  longer waits for the whole transcript.

## Implementation notes (P157)

- Window by window: the row reads `… N earlier messages (scroll up to
  load)`; PgUp, ↑ and the wheel within a page of the top fetch the 200
  entries before those drawn (`client.TranscriptWindow`, `?offset=&limit=`)
  and re-render the loaded entries in place, so the scroll (counted from
  the bottom) keeps the same lines in view. A short tail that leaves the
  screen half empty loads more after the first resize. `ctrl+f` (and
  `/search`) load all the rest in one request first, then search
  (`TestTailFirstResume`: 800 earlier entries in 4 requests, body equal to
  a full render; `TestSearchLoadsEarlierFirst`; `TestEarlierFromOlderServer`).
- An older server answers a window with the whole transcript; that
  replaces the tail at once.
- Not done: the typed transcript decode. With windows the client decodes
  at most 200 entries per step, so the map decode no longer sits on the
  first frame or on a long single fetch; changing `Options.History` to a
  typed slice would touch the CLI, the TUI and many tests for little gain.

# PRD-004: Transcript byte accounting and bounded persistence

Status: implemented · Depends on: — · Enables: 007

## Problem

`Transcript` recomputes its encoded size by marshalling the whole
transcript with `json.MarshalIndent` on every `Size()` call
(`internal/runtime/transcript.go:196-216`). The loop's critical path calls
it:

- `loop.go:263` after the user prompt, `loop.go:395` after each model call
  fallback estimate;
- `compact.go:85,122` before/after compaction;
- `tools_task.go:88,97,115` in transcript tool results.

Measured at 1,000 entries (~1.3 KiB content each): `Size()` 97–170 ms,
`Save()` 136–325 ms. `Save()` marshals again and synchronously `fsync`s the
temp file and the directory (`transcript.go:148-193`), and the loop calls
`Save()` at least after the prompt, after each tool batch, and at completion
(`loop.go:259,331,449,528`), plus transcript tool calls (`tools_task.go`).
`Prune()` calls `sizeLocked()` once per removed entry and once per
binary-search step (`transcript.go:221-250`), i.e. up to O(n²) full
marshals.

On the context path, `contextBreakdown(req)` marshals each tool schema and
tool call (`compact.go:201-224`) every turn, `transcriptMessages` deep-copies
every entry (`loop.go:888-902`), and `baseSystemPrompt` re-runs
`inGitRepo` stat walks and `loadTodos` (file read) each turn
(`loop.go:604-623`).

## Design

1. **O(1) size accounting inside `Transcript`.**
   - Track `contentBytes` (or better: exact encoded size) incrementally.
     The simplest exact approach: keep a cached marshalled form per entry
     (`entryJSON []byte`) and `cachedSize` = `len(`{"version":N,"entries":[`)`
     + sum(len(entryJSON)+commas) + `]}`. `Append` marshals only the new entry
     once (with the same indentation settings) and adds its length; `Replace`
     recomputes once; `Prune` subtracts; `Load` computes once. `Size()`
     returns `cachedSize` under the lock — O(1).
   - Keep `json.MarshalIndent` formatting identical so `Size()` returns the
     same byte count as the file (test asserts equality by marshalling once).
   - `Prune(maxBytes)` then walks entries subtracting sizes (O(n)) and the
     binary search recomputes one entry's size per step (O(log n) marshals
     of a single entry), not the whole transcript.

2. **Coalesced/debounced saves with durability point.**
   - Add a dirty flag + `Save` still flushes on demand (tests call it
     directly). In the loop, don't save after every event: save after the
     user prompt (start of run), after each tool batch (checkpoint point),
     and at completion/cancel/fail — but make the per-tool-batch save
     **asynchronous** with a write-ahead copy: `SaveAsync()` snapshots the
     encoded bytes under the lock (using the cached entry JSON, so encoding
     is O(n) copy only when changed) and writes/fsyncs on a dedicated
     goroutine; the loop waits/observes errors at the next durability point
     (before emitting `task.completed` or returning). Do not reorder writes
     for the same transcript: keep a single writer goroutine per transcript
     (channel of snapshots, last-wins coalescing).
   - fsync policy: keep atomic rename; skip the directory fsync per save
     (do it on terminal save and on process shutdown) if tests still pass;
     or make directory fsync opt-in (`TRANSCRIPT_FSYNC_DIR`) — document.
   - `Save()` at completion must be synchronous and error-checked, preserving
     crash-safety (temp file + fsync + rename).

3. **Context accounting without repeated marshal.**
   - Compute `contextBreakdown` from cached sizes: tool schemas are built
     once per run (`st.tools.schemas()` can carry pre-marshalled sizes);
     messages come from transcript entries which already have `entryJSON`
     sizes (for messages' content lengths, use `len(content)` plus cached
     tool-call JSON sizes). Total `context_tokens` fallback uses
     `tr.Size()` (now O(1)).
   - Cache the base system prompt environment facts (`inGitRepo`,
     workspace path, todos) and invalidate when the todo tool writes or the
     workspace changes; read `todo.json` from memory (the tool already holds
     the list) rather than the file each turn. Keep exact prompt text
     byte-identical to current output (assert with a golden test).
   - Avoid deep-copying entries in `transcriptMessages`: return a read-only
     view or clone only on the provider boundary if the provider mutates
     (document providers as non-mutating; add a race test).

## Compatibility

- `transcript.json` on-disk format unchanged (version 1, indented JSON).
- Tool result `bytes` values and compaction `tokens_before/after` stay
  identical numerically (same encoder).
- No API/wire change.

## Acceptance

- `BenchmarkTranscriptSizeAndSave`: 1,000 entries `Size()` < 5 µs/op, 1 alloc
  (from 97–170 ms); `Save()` remains bounded by write+fsync, not marshal
  duplication (one marshal of dirty entries).
- Test: `Size()` equals `len(json.MarshalIndent(transcriptFile{...}))` for
  random makes/edits/prunes.
- `Prune` on 1,000 entries is O(n) (benchmark; no per-entry full marshal).
- A run test with a scripted model produces byte-identical `transcript.json`
  and `context.usage` breakdown to v0.8.105.
- `go test -race ./internal/runtime/...` passes; add a test that concurrent
  `Append`+`Size` is race-free.

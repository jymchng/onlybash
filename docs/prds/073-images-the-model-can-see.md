# PRD-073: Images the model can see

Status: implemented · Wave: — · Depends on: — · Enables: —

Research: [054, update of 2026-12-23](054-other-harnesses-study.md#update-2026-12-23);
Claude Code [work with images](https://code.claude.com/docs/en/common-workflows) and
[Read](https://code.claude.com/docs/en/tools-reference);
Codex [image input](https://developers.openai.com/codex/cli/features);
Anthropic [vision](https://platform.claude.com/docs/en/build-with-claude/vision) and
[tool results](https://platform.claude.com/docs/en/agents-and-tools/tool-use/handle-tool-calls);
OpenAI [images](https://developers.openai.com/api/docs/guides/images-vision) and
[function results](https://developers.openai.com/api/docs/guides/function-calling).

## Problem

1. "Why does this page look wrong?" cannot be asked with a screenshot. `read`
   answers "not valid UTF-8 … use bash for binary content"
   (`internal/runtime/tools_files.go:99`), and `bash` cannot show it either.
2. A model that works on a web page cannot look at the screenshot its own test
   took.
3. Everything below is text: `Message.Content` (`internal/model/model.go:19`),
   `TranscriptEntry.Content` (`internal/runtime/transcript.go:20`), and the
   request builders in `internal/model`.

## Goal

The model can look at a PNG, JPEG, GIF or WebP file with `read`. Dropping a
file on the terminal, which types its path, is then enough to show it.

## Non-goals

- Pasting an image from the clipboard (added later by card #235, see the
  implementation notes), images in the API's task input, images
  returned by MCP servers, PDFs, creating images, or showing them in the TUI.
- Making images smaller. The error says what to do.

## Design

### 1. `read` returns an image

`read` recognises the four formats by their first bytes, not by the name. The
path, sandbox and permission checks stay in front, as for text. The result says
what it is (`image/png, 1280×720, 84 KB`), and `offset` and `limit` are ignored.

| Limit | Value | Why |
| --- | --- | --- |
| File size | 3,750,000 bytes | 5 MB in base64, the lowest limit in Anthropic's documentation (Bedrock) |
| Each side | 8,000 px | Anthropic's limit |
| Images in one request | 20 | above that, Anthropic applies a lower size limit to every image |

A file over a limit is an error that gives its size and the limit, and tells the
model to make a smaller copy with `bash`.

Width and height are read from the file's header by about 60 lines of our own.
Go's decoders have no WebP, and they add about 160 KB (measured, linux/amd64) to the binary.

### 2. A path the person named

A dropped screenshot is usually outside the project, where `read` may not look.
`read` may open an image there when its absolute path is in the prompt of the
task being run, as typed or with a shell's quotes and backslashes removed. This
holds only for:

- the per-user daemon (`localProjects`), where the person and the files are on
  one machine. On a shared server a caller could otherwise read the server's
  images;
- a prompt a person wrote: not a subagent's, a spawned session's or a goal-max
  phase's.

Deny rules and the sandbox still apply. The file must pass the image check
before anything about it is returned, so the exception opens no other file.

### 3. The transcript holds a reference

The bytes are copied to `images/<sha256>` in the session's state folder, beside
`tool-output/`. The entry gets
`images: [{sha256, media_type, width, height, bytes}]`. So saving the transcript
stays cheap, and the model sees the same image later, even if the file
changed. The model can edit its transcript, so the hash must be 64 hex digits
and is looked up only in that folder. A missing file becomes the text
`[image no longer available]`. Deleting the session deletes the folder;
branching a session copies it.

Older versions ignore the new field and show the text of the result.

### 4. Sending

`model.Message` gets `Images`, filled when the request is built.

| Provider | Form |
| --- | --- |
| Anthropic | `tool_result.content` becomes a list: the text, then `image` blocks with a base64 source |
| OpenAI-compatible chat | tool messages take text only, so one `user` message with `image_url` data URLs follows the last tool result of the round |
| ChatGPT (Responses) | `function_call_output.output` becomes a list with `input_text` and `input_image` |

Requests without images are byte for byte as today.

With more than 20 images in the conversation, the oldest are sent as
`[image not sent again: read it if you need it]`, ten at a time, so the cached
prefix changes once in ten images and not on each one. Compaction's summary
request sends all images as text.

### 5. Models without vision

No model list goes into the binary. As with a refused temperature
(`internal/model/temperature.go`), a request that has images and is refused as
invalid with "image" in the message is sent once more with each image replaced
by `[image: this model cannot see images]`. If that works, the provider and
model are remembered while the daemon runs. `codexHTTPError`
(`internal/model/codex.go:449`) has to mark such an answer as
`ErrInvalidRequest` first; it does not today.

### 6. Counting

Before the provider reports real usage, an image counts as
`min(⌈w/28⌉ × ⌈h/28⌉, 4784)` tokens, Anthropic's formula and highest value. It is
added wherever the transcript's size stands in for tokens, or automatic
compaction would start too late.

## Alternatives

- **A `view_image` tool**, as Codex has. One more schema in every request, for
  something `read` already means.
- **Base64 in the transcript.** Simple, but each save would write megabytes.
- **Attach images to the prompt first.** Needs changes to the task API, the
  queue, history and the composer. `read` covers the same need for local files
  and also lets the model look at its own results.

## Compatibility

Only the result of reading an image changes: it was an error. `read`'s
description gets one sentence, which changes the cached prefix once after the
upgrade. Transcripts stay readable in both directions.

## Security

Text inside an image can try to instruct the model, like any file it reads. The
rules for tools do not change. An image goes to the model provider; so does
every text file that is read. The path exception (section 2) is limited to
images, one task and the person's own words.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S73-1 | Header parsing: the four formats, truncated files, a text file named `.png`, sizes over the limit (plus a fuzz test) | `internal/runtime/image_test.go` |
| S73-2 | `read` of an image: result text, stored copy, transcript entry; the text path is unchanged | `internal/runtime/image_test.go` |
| S73-3 | The path exception: quoted and escaped paths; refused for a subagent, a shared server, a non-image and a denied path | `internal/runtime/image_test.go` |
| S73-4 | Request bodies of the three providers with and without images; two tool calls in one round | `internal/model/image_test.go` |
| S73-5 | A refusal is retried once without images and remembered; other refusals are not retried | `internal/model/image_test.go` |
| S73-6 | A forged reference (`../`, a missing hash) never opens a file | `internal/runtime/image_test.go` |
| S73-7 | The 21st image drops ten; token estimates; compaction sends text | `internal/runtime/image_test.go` |

## Acceptance

With a vision model from each provider type, "what is wrong in
`/path/to/screenshot.png`?" gets an answer about the picture. With a text-only
model the turn goes on, and the model says that it cannot see it. The binary
stays within its budget.

## Rollout

One PR; the largest of the three. If it grows too big, sections 1 and 3 to 6
ship first and the path exception (section 2) follows. Docs: `tui.md`,
`api.md`, `ARCHITECTURE.md` (the state folder). **Later:** paste from the
clipboard, images from MCP servers, images in the task API, scaling down.

## Implementation notes

Card #142 ships sections 1 and 3 to 6: `internal/runtime/image.go` and
`internal/model/image.go`. Differences from the design:

- **The tool is `view_image`, not `read`.** The Problem section missed that the
  model has had no `read` since the owner took the file tools out
  (`runtime.Options.FileTools` is off), and that stays so. A tool that shows
  pictures and nothing else has its own name, as in Codex: one argument, and any
  other file is refused with a pointer to `bash`. Where the text above says
  `read`, read `view_image`. With the file tools on, `read` shows images and
  `view_image` is not registered.
- **It counts as Claude Code's `Read`.** `Read` and `Read(path)` rules apply to
  it (a bare `Read` in deny takes it away), an agent file or `--tools` that
  lists `Read` gets it, and hooks see it as `Read` with `file_path`.
- **Section 2 followed in card #162.** The mark is positive: the TUI lists the
  paths the person typed or dropped in the task metadata `named_files`, and no
  other code sets it, so a new kind of task has no exception until someone gives
  it one. The daemon also ignores the mark on a task that is a subagent's, a
  message's, a wake's, a schedule's or a workflow phase's.
  - The TUI finds the paths, not the runtime: only it knows typed text from
    pasted text. A path inside a paste that holds anything else does not count,
    since such text often comes from a page or a log. A paste that is only a path
    is a dropped file.
  - Not covered: `-p`, `run`, the prompt on the command line, messages into a
    running turn, prompts typed for another session or a subagent. A script or
    a page may have written the first three. Claude Code asks before reading
    outside the working directory ("File reads: No [approval required], within
    the working directory and additional directories",
    [permissions](https://code.claude.com/docs/en/permissions)), and `-p` has
    nobody to ask.
  - As in Claude Code, a deny rule is matched against "either the named path or
    the file it resolves to" (same page, "Attachments through a symlink"), and it
    covers "an image whose path you paste or drag into the prompt". Stricter
    than there: a named file that is itself a link is refused, and so is a path
    on the network (`\\server\…`, `/net/…`), for which Claude Code asks.
  - Windows and some terminals do not mark a paste: it comes as single keys.
    Eight or more keys less than 20 ms apart are taken for one. On a very slow
    connection such a paste can still look like typing.
  - Limit: a prompt recalled from an earlier run's history counts as typed, with
    a short paste that was in it.
- **A limit on bytes as well.** Twenty images of the largest size are 100 MB in
  base64, more than a request may have. The images of one request are held to
  15,000,000 bytes (20 MB in base64) too. When a limit is passed, the oldest go
  until at most 11 and half of the bytes are left.
- **Warm compaction keeps the images.** Its request must equal the turn's, or
  the cached prefix is lost (PRD-057). The separate summary request is text, as
  designed. After either, only the kept entries still have images.
- **A picture the provider refuses** (too large, damaged) is not taken for a
  model that cannot see: it is replaced for that request only. Refusals are also
  recognised for servers that say "content must be a string", for gateways that
  list the "supported content blocks" without images, and for llama.cpp,
  which answers with status 500, a status that is otherwise retried.
- **Links.** `view_image` also checks deny rules against the file a link leads to.
- Provider errors lose any run of 200 or more base64 characters, because some
  servers repeat the request they refuse.
- A copied conversation (`/branch`, `--fork-session`, `--bg`) names its source in
  `images_from` when the transcript is stored, and the server copies the images.
- Copies are removed with the session, not when compaction or `/rewind` drops
  the entry.
- **Pasting from the clipboard: card #235** (`internal/tui/clipboard_image.go`,
  `internal/server/pasted_images.go`). The keys and the token are Claude Code's:
  "`Ctrl+V` or `Cmd+V` (iTerm2) or `Alt+V` (Windows and WSL)" "inserts an
  `[Image #N]` chip at the cursor"
  ([interactive mode](https://code.claude.com/docs/en/interactive-mode)).
  - The system's own tools read the clipboard; nothing is linked in. Plain text
    in the clipboard wins over a picture beside it (a spreadsheet offers both).
  - The TUI keeps the bytes in memory, the last 20 pictures. On Enter it writes
    those whose tokens are still in the prompt to `~/.onlybash/pasted/` and names
    them in `pasted_images`: a request to the API may have 4 MiB, less than one
    picture in base64. The daemon moves them to the session's `images/` and puts
    the references on the prompt's entry. So it needs the daemon on the same
    computer. Files nobody took go after a day.
  - The daemon takes only names of 32 hex digits, no links, and nothing for a
    task that a person did not write, so the mark opens no other file.
  - Before sending, the TUI asks `GET /v1/models` (`no_vision`) whether the model
    is known to take no images: a refusal remembered under section 5, or the
    provider's list (OpenRouter's `architecture.input_modalities`, Mistral's
    `capabilities.vision`, Anthropic's `capabilities.image_input`). If nothing is
    known, the prompt goes out and section 5 applies.
  - A message to a running turn is text, so a prompt with a picture waits for
    the turn's end.

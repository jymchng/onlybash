# Claude Code TUI reference (captured)

Observations from Claude Code v2.1.339 running in tmux against
`gpt-6-luna` on 2026-12-11. Dimensions tested: 130x45 and 70x30.

## 1. Startup screen

```
 ▐▛███▛█   Claude Code v2.1.339
▝▜██████▀  gpt-6-luna with xhigh effort · API Usage Billing
 ▝▝   ▝▝   /tmp/claude_study
```

* Three-line ASCII logo in the accent colour, right column starts at a fixed
  column (~11).
* Line 1: product name + version, bold.
* Line 2: model · effort · billing — dim.
* Line 3: working directory — dim.
* One blank line after the block.
* Update notices render below as plain dim text, and are dismissible.

## 2. Conversation rendering

```
❯ list the files here and explain what you see

  Thought for 15s, listed 1 directory

● Current directory is empty. . means here; .. means parent directory.
  No files or hidden files present.

✻ Brewed for 18s · done 6:19 PM
```

* **User turn**: `❯` accent glyph at column 0, then the text. Blank line after.
* **Status line**: two-space indent, dim, past-tense summary —
  `Thought for Ns, <what it did>`. Blank line after.
* **Assistant**: `●` accent glyph at column 0, first line flush; continuation
  lines get a two-space hanging indent. Markdown renders inline (headings,
  bullets, code); long text rewraps on resize. How OnlyBash draws it:
  [Elements](tui.md#elements).
* **Cost line**: `✻ <verb> for Ns` dim; the verb rotates per turn
  (Brewed, Pondered, Worked, Noodled, Marinating, Simmering, Cogitating...).
  Additional facts separated by `·`.
* Between turns there is exactly **one blank line** — no rules, no boxes.

## 3. Streaming / working state

```
✽ Pondering…
  ⎿  Tip: Say "fan out subagents" to run work in parallel
```

* Spinner glyph cycles `· ✢ ✳ ✶ ✻ ✽` with a live verb + ellipsis.
* A dim, indented **tip** line with a `⎿` connector appears under the spinner,
  rotating on a timer.
* While running, the footer gains ` · esc to interrupt`.
* The streamed answer does **not** appear until the turn completes — only the
  spinner is live.

## 4. Input area

```
─────────────────────────────────────────────────────────────────────
❯ /do
─────────────────────────────────────────────────────────────────────
  [CAVEMAN]
  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt · ← 3 agents
```

* Two full-width `─` rules frame a single-line `❯` input.
* The input is *anchored to the bottom*; history scrolls above it.
* Empty input shows the placeholder `Try "how does <filepath> work?"`.
* Multiline input grows upward as more lines are typed.
* Enter submits; shift+tab cycles modes; ctrl+c twice exits; ctrl+l clears.

### Slash-command menu

Typing `/` opens a menu **above the upper rule**:

```
  ❯ /doctor      Health-check your setup and fix issues: installation, ...
    /doherty-threshold   Apply the Doherty Threshold — keep system ...
```

* Two-column layout: command name left, dim description right.
* Selected row is marked `❯` and is highlighted; others indent with spaces.
* Filtering narrows as you type (`/do` → 2 rows).
* Up/down navigate; enter selects; esc closes.
* Menu height is capped (~8 rows) and scrolls.

### Mode chips

shift+tab cycles Claude Code's permission modes: `⏵⏵ auto mode on` →
`⏸ manual mode on` → `⏵⏵ accept edits on` → `⏸ plan mode on` → auto
(`⏵⏵ bypass permissions on` joins only with `--dangerously-skip-permissions`).
The runtime enforces each one; see `docs/api.md`, "Permission modes".

## 5. Footer

```
  [CAVEMAN]
  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt · ← 3 agents
```

* Mode chip on its own line, dim.
* Status line: mode text, hints, live facts (`← 3 agents`, `ctx %`,
  spend). All dim. Nothing here is boxed.

## 6. Resize behaviour

At 70x30 the same transcript rewraps to the narrower width — text reflows, the
input frame shrinks, nothing truncates or overflows. History above the visible
area is reachable by scrolling.

## 7. Colour palette

| Role | Treatment |
| --- | --- |
| Accent (logo, ❯, ●, selected row) | warm orange/pink |
| Dim meta (status, footer, cost, rules) | grey 240-ish |
| Body | default foreground |
| Success / errors | green / red, used sparingly |
| Code | inline code tinted; blocks keep default fg |

## 8. Tool call rendering

Captured from a real Write + Read sequence:

```
● Write(z.md)
  ⎿  Wrote 1 line to z.md
      1 hello from claude code

  Thought for 3s, read 1 file
```

* The tool call itself renders as `● ToolName(arg)` using the same accent
  bullet as assistant messages — it is part of the conversation flow.
* The result renders beneath with a `⎿` connector, indented two spaces.
* Result detail (e.g. file content preview) is indented further with line
  numbers where relevant.
* The following status line counts the actions performed ("read 1 file").

## 9. Animation behaviour (captured)

Sampled at 250–350ms intervals during live turns:

* **Frame set**: `·`, `✢`, `*`, `✶`, `✽`, `✻` — six glyphs, but the cycle is
  *not* a strict loop: samples show `✻→✽→✽→*→·→·` and `✻→✽→✻→✢→·`. Adjacent
  duplicates appear, so the frame advances on a timer (~120–250ms) with some
  randomisation rather than a fixed sequence.
* **Verb**: independent of the glyph — the same verb persists across many
  frames (`Boondoggling…`, `Orbiting…`, `Pondering…`, `Clauding…`) and changes
  every few seconds. Verb + `…` always follows the glyph.
* **Spinner is ephemeral**: it renders only while the turn runs, then is
  replaced by the status line (`Thought for Ns, ...`).
* **Tip line**: a dim `⎿ Tip: ...` line under the spinner, rotating on a slower
  timer (seconds) — e.g. `⎿ Tip: Say "fan out subagents" to run work in parallel`.
* **Footer changes while running**: gains `· esc to interrupt`.
* **Cost line settle**: when the turn ends the last spinner verb reappears as
  the past-tense cost verb (`✻ Worked for 11s`).

## 10. Interaction patterns to reproduce

1. Bottom-anchored input with scrollback above — never the reverse.
2. One blank line between conversation blocks.
3. Slash menu above the upper rule with two-column rows and `❯` cursor.
4. Mode cycling purely via shift+tab, reflected in the chip + footer text.
5. Spinner + rotating tip while working; `esc to interrupt` appears in footer.
6. Dim is the default voice; accent is reserved for markers.
7. Everything rewraps on resize; no hard truncation.

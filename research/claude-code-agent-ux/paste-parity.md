# Paste in the input bar — Claude Code 2.1.353

Measured 2026-12-19 in tmux with bracketed pastes (`tmux paste-buffer -p`).
Raw captures: `screenshots/paste-2.1.353-final.txt` (Claude Code),
`screenshots/paste-onlybash-final.txt` (OnlyBash). Side by side:
`evidence/164-paste-parity.txt`.

* A bracketed paste is never sent by itself; Enter sends.
* Inline when the text has ≤ 2 line breaks and ≤ 800 characters: inserted at
  the cursor, `❯` on the first row, later rows indented two columns.
* Otherwise one token: `[Pasted text #N +K lines]`, where K is the number of
  line breaks (a trailing newline counts), or `[Pasted text #N]` with none. N
  counts up for the whole session, even after the prompt is cleared.
* While a token is in the prompt the footer reads `paste again to expand`.
  Pasting the same text again replaces its token with the text.
* The token is one unit: Backspace right after it deletes it; ← / → step over it.
* Sent prompt and transcript show the expanded text; ↑ history shows the token.
* Unbracketed tmux paste (`paste-buffer` without `-p`) turns LF into CR, so
  each line arrives as Enter and is sent. This is what P92 measured.

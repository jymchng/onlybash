# Card #295: what the captures of v0.8.161 showed wrong

Captures of the real program in tmux with a stand-in model (no network).
`.txt` is the plain screen, `.ansi` has the colours (`cat` it).

- `before/`: commit 40ec20f (card #252, on which this builds).
- `after/`: this branch.

| File | Typed | Shows |
|---|---|---|
| `03-context-at-100`, `04-context-at-60` | `/context` at 100 columns, then the window at 60 | before, the texts break into the picture; after, they stand under it |
| `05-usage-at-60` | `/usage` | values cut with "…"; after, whole |
| `06-config-at-60` | `/config` | the same |
| `07-p-output-at-60` | `onlybash -p 'para'` in a shell | words broken by the terminal; after, lines break between words and the long path stays in one piece to copy |
| `08-message-at-60` | `onlybash -p --permission-mode wrong-mode-name x` | the same for a message |

A long text without spaces in an answer is mended by card #252: see
`evidence/card-252/`, `02-made-60-wide`.

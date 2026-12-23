# Card #312: a question waits behind an open panel

Real binary in tmux, a stand-in model on localhost, temporary home. Before:
`7cd0d4a` (v0.8.163). After: this branch. `-100` and `-60` are the columns.
`.txt` is plain, `.ansi` has the colours (`cat` it).

| Files | Typed | Shown |
|---|---|---|
| 01–04 before | manual mode; a prompt that runs `sleep 9`, then `touch g1`; `/export`, `2`, `my-notes`, then `.md` and Enter | The question takes the panel's place. The Enter meant for the file name ran `touch g1`. |
| 05, 06 before | auto mode; a third risky command in a row while `a draft` is in the prompt line; then ctrl+u | The two minutes run on with a draft. At 60 columns the advice is cut after `↑`. |
| 07–10 after | as 01–04 | The panel stays and says that a question is waiting. Enter saves `my-notes.md`; then the question comes, and `touch g1` has not run. |
| 11 after | `/changelog`, `sand`, ↓ | The search and the row are kept. |
| 12 after | `/usage`, then esc twice within 415 ms | The second esc is not a "No": the question is still open. |
| 13 after | ← to the agents hub | The hub says it too. |
| 14 after | as 05 | No countdown while a draft is there. |
| 15, 16 after | the same without a draft; PgUp | The whole advice is shown. PgUp scrolls, so `PgDn … to follow` is true. |

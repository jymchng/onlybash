# Long text, typed or pasted at once (card #537)

`before` is the released v0.8.219, `after` this branch, both in tmux at 100 and 60
columns with a stand-in model and an empty home folder. After the text no other
key was pressed; the screen was taken six seconds later. `.txt` is the screen as
text, `.ansi` the same with its colours (`cat` it).

| File | What was typed | Before | After |
| --- | --- | --- | --- |
| `1-early-680` | 680 characters while the program starts | | all in the prompt (#1032, which was never released, showed none) |
| `2-early-256` | 256 characters while it starts | an empty prompt until the next key | all in the prompt |
| `3-early-umlauts` | `x`, 180 of `äöü`, `END` while it starts | the letter that byte 256 cuts in two is missing | all in the prompt |
| `4-early-enter` | a line of 404 characters and Enter while it starts | | sent and answered |
| `5-pasted-1000` | 1,000 characters pasted into the prompt | an empty prompt until the next key | `[Pasted text #1]` |
| `6-pasted-umlauts` | the text of 3 pasted | an empty prompt until the next key | all in the prompt |

# Card #276: a permission prompt does not take the keys you are typing

tmux, a stand-in model, manual mode. `.txt` is the plain screen, `.ansi` has the colours (`cat` it). The number at the end of a name is the window's width.

Before: commit a1a4e9b (dev). After: commit ccf02d2 (PR #352).

Typed: `after 3s run: touch made.txt`, Enter, and at once, word by word, `I think that in the test folder there are 2 files missing`. The model asks for the command after 3 seconds, in the middle of the sentence.

| File | Shows |
| --- | --- |
| 01 | Before: the prompt has arrived; what is typed from now on does not reach the prompt line |
| 02, 03 | Before: the `2` of the sentence chose "Yes, and don't ask again"; `made.txt` was made and part of the sentence is gone |
| 04, 05 | After: the prompt waits above the whole sentence, and its last line says how to answer; no file was made |
| 06 | After: Enter pressed twice: the sentence is queued, the prompt is still open, no file |

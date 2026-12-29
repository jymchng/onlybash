# `spellcheck`

The built program in tmux at 100 and 60 columns with the real aspell 0.60 and its English dictionary, a made-up home and a stand-in for the model.

| File | What it shows |
| --- | --- |
| `spelling-*.txt` | the prompt as text; nothing moves |
| `spelling-codes-*.txt` | the same rows with their escape codes: "defualt", "colour" (the dictionary is `en_US`), "teh" and "worng" are underlined; the path, the flag and the word in backticks are not; "befor" is only after the space that ends it |
| `no-checker-100.txt` | without a checker the line above the prompt says so once |

Seen failing without the code: `TestWords`, `TestAnswers`, `TestFind`, `TestSpellcheck`.

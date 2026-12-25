# Card P25: Claude's models as the provider lists them

The real binary in tmux, with a stand-in model server whose `/models` answers in the
form of Anthropic's documentation (`max_input_tokens`, `lifecycle`). Started with
`--model opusplan --permission-mode plan`. Each screen at 100 and 60 columns; `.ansi` has the colours.

| Screen | Shows |
| --- | --- |
| 01 | the first prompt, in plan mode, goes to the newest Opus; after shift+tab the next goes to Sonnet |
| 02 | `/context`: the smaller window of the two models, and compaction below it |
| 03 | `/model opus`: the alias below the models it may stand for; the retired model is not in the list |

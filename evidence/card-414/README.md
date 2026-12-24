# Card 414: a rate limit waits on the same model

The built program in tmux against a stand-in model whose provider always answers 429
with `Retry-After: 6`, one retry allowed, `fallbackModel` set to another model. 100 and
60 columns; `.ansi` has the colours.

| Files | What they show |
| --- | --- |
| `before-01-*`, `after-01-*` | the wait: before without a word on how to end it |
| `before-02-*`, `after-02-*` | the retries are used up: before another model answered; now the turn ends, names the limit and says what to do |
| `after-03-*` | Esc ended a wait; the conversation is still there |
| `after-04-print.txt` | the same with `-p` |

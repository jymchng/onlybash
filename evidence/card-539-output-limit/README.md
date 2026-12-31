# A provider that takes no output limit

The real binary in tmux at 100 and 60 columns. The stand-in for the model answers HTTP 400 to every request that has
`max_completion_tokens`, `max_tokens` or `reasoning_effort`, with `Unsupported parameters: …` and their names.
Typed: `/effort high`, `hello one`, `hello two`.

* `before-*`: v0.8.216. Each turn ends with the refusal.
* `after-*`: this branch. The first turn is answered, and one line each says what is left out; the second says nothing more.
* `sent.txt`: which fields each request had, after the change. The second turn is one request.

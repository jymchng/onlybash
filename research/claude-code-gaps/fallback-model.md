# Fallback models in Claude Code

Read on 2026-12-24 in the public documentation: `model-config` ("Fallback
model chains"), `errors`, `cli-reference` and `settings`.

- The chain runs when the primary model is overloaded, is not available (for
  example retired), or returns another server error that is not retried away.
- These errors stay on the current model: rate limits, transport errors,
  authentication, a request that is too large, a denial by policy.
- Entries are tried in order until one accepts the request.
- A notice says that the model was switched. It holds for the current turn;
  the next message tries the primary model first.
- At most three models count after duplicates are removed. `"default"` is the
  default model, and entries outside `availableModels` are dropped.
- `fallbackModel` is an array and is taken whole from the file with the
  highest precedence. `--fallback-model` goes before it.
- Subagents use the chain. `/status` does not show it.

OnlyBash does the same since card 356, with two differences:

- A rate limit starts the chain once the retries are used up. The owner decided
  so (GitHub issue #48).
- A compaction asks the model the turn is on, and does not start the chain by
  itself.

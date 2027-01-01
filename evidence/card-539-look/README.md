# `/effort` as Claude Code draws it

The real programs in tmux. `claude-code-*` is Claude Code v2.1.355, cut from the panel's first line (or the first reply) down;
`before-*` is OnlyBash v0.8.216, everything else this branch with a stand-in for the model. `.ansi` has the colours.
The number is the width in columns. What was compared and what differs:
[research/claude-code-agent-ux/effort.md](../../research/claude-code-agent-ux/effort.md).

| File | Typed | Shows |
| --- | --- | --- |
| `*-levels-*` | `/effort`, then `→` from `low` to `max`, `Tab`, `←` `←` | each level chosen in turn, the last one `high` with ultracode on; at 40 `medium` and `max` |
| `*-esc-*`, `*-chosen-enter-*` | `esc`; `s`; `→` `Enter` | what stands in the conversation after it |
| `after-start-100` | nothing | the level above the prompt for a few seconds |
| `custom-slip-100`, `custom-chosen-60` | `→` from `max`, `hihg` `Enter`; `turbo` `Enter` | the place for a level of one's own |
| `opus46-left-60` | `End` `←` | Opus 4.6 does not take `xhigh`: what it runs as |
| `limit-open-100` | `/effort` | `"maxEffortLevel": "high"` in the settings |
| `out-before-100`, `out-after-*`, `out-sent.txt` | `/effort xhigh --session`, `hello`; `maxEffortLevel` `medium` written into the settings by another program; `hello again` | the first line and the status line (`"effort"`) say what was sent, and what was sent |
| `costly-*` | `End` `Tab` `Enter` after an answer with 120,000 tokens in the cache (one column narrower) | the question before a change that costs |
| `model-100` | `/effort max`, `/model` | the same level there |
| `de-end-*` | `End`, with `"interfaceLanguage": "de"` | German |
| `light-open-100.ansi` | `/effort` | the light theme |
| `reader-said-100` | `/effort`, `/effort turbo`, `/effort hihg`, `/effort status` with `ONLYBASH_AX_SCREEN_READER=1` | words in place of the slider |

# The effort limit, the extra body and a limit that is no level

Commit 410848ac7 with the stand-in model, at 100 and at 60 columns. `ONLYBASH_EXTRA_BODY` is
`{"reasoning_effort":"max","top_k":3}` and the managed settings say `"maxEffortLevel":"LOW"`.

| Screen | Typed | Shows |
|---|---|---|
| `2-second` | `first hello`, `second hello` | the notice comes with the first turn only |
| `3-compact` | `/compact` | compacted, no second notice |
| `4-turbo` | the limit changed to `"turbo"` while it runs, then `third hello` | nothing is sent, and the message names the word |

What arrived at the model: effort `low` and `top_k` 3 for both turns and the summary, nothing for the
third prompt. `/btw` and `/compact` stop in the same way while the word is wrong. The temporary folder's name is replaced by `/tmp/demo`.

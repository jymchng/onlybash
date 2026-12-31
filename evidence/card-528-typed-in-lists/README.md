# What is typed in a list or sheet arrives (card #528)

The real program in tmux, with a stand-in model, in windows of 100 and 60 columns. `before` is v0.8.216, `after` is this change.
Every key was sent by itself, a tenth of a second apart. `.ansi` has the colours.

| Typed | Before | After |
| --- | --- | --- |
| ctrl+f, then `red fox`, in a conversation with "the red fox and the redfox" (`*-search`) | `⌕ redfox`, the space is gone and the match is another word | `⌕ red fox` |
| `/permissions`, then `src/a` (`*-permissions`) | `⌕ srca`, the slash is gone | `⌕ src/a` |

`TestTypedLettersReachTheirField` types the same text in 24 fields, one, two, three and five letters to a read. The other 22 had every letter before too.

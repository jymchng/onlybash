# Notices above the prompt on an idle screen

The real programs in tmux with a stand-in for the model: `before-*` is v0.8.221, `after-*` this branch. The first number is
the seconds since the key with nothing typed after it, the second the width in columns. `.ansi` has the colours.

| File | Typed | Shows |
| --- | --- | --- |
| `*-focus-2-*` | `/focus` | the notice `Focus view on · /focus to turn it off` |
| `*-focus-9-*` | nothing more | before: it still stands there; after: it is gone |
| `*-suspend-9-*` | `Ctrl+Z` in a window without a shell | before: `There is no shell to go back to` still stands there; after: it is gone |

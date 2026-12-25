# Pictures that are too large are made smaller (card P29)

A release build of the branch in tmux, 100×34, with a stand-in model that only
says what it received. `screen.png` has 9000×1200 pixels, `film.gif` 9000×100;
the limit is 8000 pixels a side.

- `01-large-png-made-smaller`: `@screen.png` in the prompt, then the agent
  opens the same file. The model gets 2576×343 pixels and is told the first size.
- `02-large-gif-refused`: a GIF is refused with its size and the limit.
- `03-after-a-resize-to-60-columns`: the same conversation in a narrow window.

Size, linux/amd64, Go 1.26.12, release flags: 29,630,626 bytes, 159,744 more
than without the change.

# Card 357: screen reader mode, colours, reduced motion

The real program in tmux with a stand-in model, at 100 and 60 columns.
`before-*` is dev at fca46557, `after-*` this branch.

- `before-*/01`: a permission question today: boxes, a moving pointer, redrawn in place.
- `after-*/`: the same with `--ax-screen-reader`: labelled lines, the question as a numbered
  list, a wrong number and then `y`, deleted words read out (in `after-100/06`), the pages of `/config`, the end.
  `after-100` also has the window made 60 columns wide while it runs.
- `light-before`, `light-after`: the light theme's colours (`cat` the `.ansi` file on a white
  background): the pink, the grey and the cyan are darker.
- `motion-1`, `motion-2`: a turn that works with `prefersReducedMotion`, two seconds apart:
  nothing moves (without the setting the sign and its shade change).

# Screen reader mode: an Enter at the first line (card #535)

`onlybash --ax-screen-reader` in tmux with a stand-in model, 24 rows. `hi` and Enter were typed at the moment in which tmux had the
first line, `[Screen Reader Mode: on via flag]`. The program ran at the lowest priority on one processor, together with tmux.

* `01`, `02`: v0.8.216, at 100 and 60 columns. The Enter came before the program read the terminal key by key. It arrived as the end of
  a line, and `hi` is not sent. This happened in 2 of 6 starts at 100 columns and in 3 of 3 at 60.
* `03`, `04`: with this change. `hi` was sent in 5 of 5 starts and in 8 of 8.

Starts in which the first line was there before the keys could be typed are not counted.

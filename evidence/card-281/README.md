# Card #281: /model and /effort say what a change costs

The real binary in tmux, 30 rows, with a temporary home and a stand-in model.
Its first answer reports no cached tokens; the later ones report 182,340 tokens
read from the cache. The settings have a price for both of its models
(gpt-standin-1: 1.25 input, 0.125 cached; standin-2: 5 input). "before" is dev
at d1f38b8f, the rest is this branch. `.txt` is the screen as text, `.ansi` the
same with colours (`cat` it).

Typed: `/effort low --session` (a new conversation: no question), `hello there`,
`and again`, `/effort high`, esc, `/effort high`, enter, `/model`, `standin-2`,
enter, esc, enter, enter.

| File | Shows |
| --- | --- |
| 01, 02 | before: `/effort high` is applied without a word (100 and 60 columns) |
| 03 | before: so is another model |
| 04, 06 | `/effort high` asks |
| 05, 07 | choosing `standin-2` in `/model` asks |
| 08 | after esc: the effort is still low |
| 09 | after enter: it is high |
| 10 | after esc on the model: the list again, nothing changed |
| 11 | after enter: the model is changed |
| 12 | the question after the window went from 100 to 60 columns |

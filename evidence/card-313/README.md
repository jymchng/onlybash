# Card #313: texts that were still cut at 60 columns

The real program in tmux, 30 rows, with a stand-in model and a temporary home.
"before" is dev at d1f38b8f, "after" this branch; the number is the width.
`.txt` is plain, `.ansi` has the colours (`cat` it).

The project's `CLAUDE.md` imports `docs/rules.md`, `docs/link.md` (a link out of
the project) and `docs/gone.md` (missing). For 06, 07 and 10 it also has
`.claude/commands/usage.md`. For 04 there are no settings.

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `y` to the trust question | before, the terminal breaks the path and the last sentence; after, the path has a row of its own |
| 02, 08 | `n`, then `/memory` | before, three paths end in "…"; after, all are whole |
| 03 | `run: cat /etc/hostname > …/o1`, `/permissions`, left, down | before, the reason ends in "…"; after, it is whole |
| 04 | `onlybash` with no provider | before, `onlybash auth login anthropic` and `onlybash config providers` break; after, no command does |
| 05, 09 | `hello`, `/usage` | before, the keys d, w, m, r are 13 rows down; after, in the last line |
| 06 | `/us` | after, the menu says that `/usage` replaces the built-in one |
| 07, 10 | `/usage now` | after, so does the first use |
| 11, 12, 13 | the first start after an update; the turn of 03; `/skills` | were whole on dev already (cards 252, 295 and the second stack) |

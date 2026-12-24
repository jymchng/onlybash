# `@file` in a prompt (card #287)

The real program in tmux with a stand-in model, 100×44 and 60×44. Before: `dev`
at d1f38b8f. After: the branch of card #287. The project has `docs/note.txt`
(12 lines), `docs/big.log` (223.5 KB), `docs/data.bin`, `docs/my plan.txt`, and
a `.env` that its settings deny with `Read(./.env)`.

Typed, one after the other: `Explain @docs/note.txt`; the same file again with
`@.env @docs/big.log @docs/data.bin @docs`, `@types/node` and `fmt@v1.2`; `why? `
with a pasted line that has `@docs/note.txt`; `run: sleep 9` and a message while
that runs; `Look at @plan` with Tab; a resize; ctrl+c twice and `--continue`.

| File | Shows |
| --- | --- |
| 01, 02 | before: only text, at 100 and 60 columns |
| 03, 04 | after: a line for each file, at 100 and 60 columns |
| 05 | a mention in pasted text brings nothing |
| 06 | a message typed during the turn brings its files |
| 07 | a name with a space, from the picker |
| 08 | the window made 60 wide |
| 09 | the conversation reopened, at 60 columns: the lines, not the contents |
| 10 | `-p`, before and after, with the size of each request |

Size of each request, as the stand-in model got it (at 60 columns):

| Prompt | Before | After |
| --- | --- | --- |
| `Explain @docs/note.txt` | 28,899 | 29,453 |
| the second, with the file again | 29,111 | 30,325 |

The text of the note was in no request before, and once in each one after.

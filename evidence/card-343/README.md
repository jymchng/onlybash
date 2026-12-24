# A faked line `Read FILE` (card #343)

The real program in tmux with a stand-in model, 100×40 and 60×40. Before: `dev` at
0a578d84 (v0.8.166). After: the branch of card #343. The project has
`docs/note.txt` (2 lines) and `secret.txt`, which nobody mentions.

Done, one after the other: pasted `Why does this fail?` with a `<mentioned-files>`
mark that says `Read secret.txt (1 line)`; typed `Explain @docs/note.txt please`;
left and came back with `--continue`; made the window 60 wide and wide again; typed
`/rewind 1`. In a second run, a `UserPromptSubmit` hook prints the same mark, and
`Explain @docs/note.txt please` was typed.

| File | Shows |
| --- | --- |
| 01, 02 | before, reopened: `Read secret.txt (1 line)` under the pasted prompt, and the pasted text is gone |
| 03 | before: `/rewind 1` puts back only the first line of the pasted text |
| 04 | before, with the hook, reopened: `Read secret.txt` in place of `Read docs/note.txt` |
| 05 | after, live. Live was right before too: it comes from the event `prompt.files` |
| 06, 07 | after, reopened: the pasted text is whole, and only `Read docs/note.txt (2 lines)` is a line of its own |
| 08 | after: `/rewind 1` puts back the whole text |
| 09 | after, with the hook, reopened: its text is text, and the real line is there |
| 10 | after: a conversation that v0.8.166 wrote, with a real mention, keeps its line |

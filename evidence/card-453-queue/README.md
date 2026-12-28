# `↑` takes back what waits (card #453, part 2)

The built program in tmux, at 100 and 60 columns, against a stand-in model that runs `sleep`.

| File | What it shows |
| --- | --- |
| `03` | two messages (handed to the running turn), `/compact` and a `!` line wait, all in gray (see the `.ansi`), and a draft is typed |
| `04` | `↑`: the messages and the command are back, one on each line, ahead of the draft; the `!` line stays queued |
| `06` | only `!` lines wait and the prompt is empty: `↑` takes them back in shell mode |

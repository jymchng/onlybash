# Card #266: a script called ls is not the read-only ls

Real binary in tmux with a stand-in model, a temporary home folder and a project
that holds a script `./ls`, which makes a file `MADE` and says "I am the script,
not ls". Files end in `.txt` (plain) and `.ansi` (colours: `cat` it). 100 columns,
or 60 where the name says so. Before: commit a1a4e9b. After: commit 5ef7ff1.

| Files | Typed | Shown |
|---|---|---|
| 01, 02 (60) | `run: ./ls`, manual mode, before | the script ran without a question |
| 03, 04 (60) | `run: ./ls`, manual mode, after | a question; `MADE` was not made |
| 05 | `run: PATH=. ls`, manual mode, after | a question that names the variable |
| 06 | `run: ./ls`, accept edits, after | a question |
| 07 | `run: ./ls`, plan mode, after | refused |
| 08 | `run: ls`, manual mode, after | the real `ls` runs without a question |

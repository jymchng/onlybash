# Card #285: a comment with the answer to a permission prompt

The real binary in tmux, with a stand-in model on this machine that calls `bash`
for `run: CMD` and repeats what the tool returned. Manual mode, 100x30 and 60x30
(the number at the end of the file name). `.txt` is the plain screen, `.ansi` has
the colours (`cat` it). "Before" is `dev` at d1f38b8f.

| File | Typed | Shows |
| --- | --- | --- |
| 01-before | `run: touch b.txt`, down to "No", Tab, `call it d.txt` | Tab and the text do nothing |
| 02-before | Enter | the turn ends |
| 03 | `run: touch b.txt`, Tab on "Yes", a long comment that starts with `2` | the text wraps; the digit picks no row |
| 04 | Enter | the command ran; the model got the comment with the result |
| 05 | `run: touch c.txt`, down to "No", Tab, `call it d.txt` | the field on "No" |
| 06 | Enter | nothing ran, the model got the reason and went on |
| 07 | Esc in the field of a third prompt, exit, `onlybash -c` | the comments are still there; Esc stopped that turn |

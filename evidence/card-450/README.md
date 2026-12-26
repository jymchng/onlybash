# Card 450, part 1: select with the mouse, and it is copied

The real binary of this branch in tmux at 100 and 60 columns, with a stand-in model. The mouse is sent as the terminal
sends it. tmux's own buffer was read after each copy (`tmux show-buffer`); it held the text given here. The marked part is seen in the `.ansi` files (`cat` them).

| File | What was done | Shows |
| --- | --- | --- |
| 02 | the button held, over a prompt that is wrapped | what is marked, in reverse |
| 03 | let go | `Copied 122 characters`, once with the key for the terminal's own selection. The buffer had the prompt in one line, without `❯` and margins |
| 04 | three clicks | the whole line, also over its wrapped rows |
| 05 | `Shift+←` twice, then `Ctrl+C` | copied without the last two characters; the program goes on |
| 06 | held at the top edge of a long answer for a second | the view went up, and all of it was copied |

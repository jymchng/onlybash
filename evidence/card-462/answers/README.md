# Card #462, part 2: the code of an answer keeps its indentation

The built program in tmux at 100 and 60 columns, with a made-up home and a stand-in model that answers with a
Python function.

- `plain-before-*`: `onlybash --json 'show code'` without `-p`, which prints the conversation plainly; the code
  has no indentation, and `r  # about` has lost a space
- `plain-after-*`: the same with this change
- `no-color-*`: the conversation with `NO_COLOR=1`. The program as it was gives the same: the answer is drawn
  without colours, and what the mouse marks (`03-what-was-copied.txt`) has its indentation

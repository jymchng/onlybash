# A prompt keeps its indentation (card #471)

The real program in tmux with a stand-in model, at 100 and 60 columns: `before-*` from the
code before, `after-*` with the change. `walk.sh` is the script (tmux and stand-in as in the
earlier cards). `.txt` is the screen as read, `.ansi` with its colours; `copied.txt` is what
dragging over the prompt put on the clipboard.

1. a function of three lines pasted under a question, before Enter
2. the same in the conversation
3. a list with levels, sent as one pasted text
4. the conversation resumed

Before, the conversation showed all lines at the left edge and left out the blank line. The
model's answer repeats the end of what it received: the last line had lost its indentation
there too.

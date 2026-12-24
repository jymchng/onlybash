# Status line

The built program in tmux at 100 and 60 columns, with a stand-in model. The
status line is a shell script with two lines of output, `padding` 1 and
`refreshInterval` 5. `.ansi` files have the colours (`cat` them).

- 01: it runs at the start, before the first prompt.
- 02: after an answer the counts are new.
- 03: `session_name` after `/rename`.
- 04: parts of the JSON that the command gets, cut at the window's edge.

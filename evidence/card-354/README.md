# Some lines of a file, and a hook for a turn that failed (card #354)

The real program in tmux with a stand-in model that repeats the end of what it got,
100×60 and 60×60. Before: `dev` at fca46557. After: the branch of card #354.

Done: approved a `StopFailure` hook (matcher `rate_limit|server_error`) that saves its
input and ends with exit code 2; typed `what is in @docs/note.txt#10-12`, then mentions
of one line, of lines past the end of a file, of a file called `a#2.txt`, behind the end
and the wrong way round; left and came back with `--continue`; made the window 60 wide
and wide again; `/rewind 2`; `please fail`, which the stand-in answers with HTTP 429;
typed `/perm`.

| File | Shows |
| --- | --- |
| 01 | before: Enter behind `#10-12` does not send, it only closes a picker that shows nothing |
| 02, 11 | before, after a second Enter: no lines go along and nothing is said, but `a#2.txt` does |
| 03 | before: the turn fails, and no hook hears of it |
| 04, 05, 06 | after, live and reopened: a line for each mention with its range, or why it was not read |
| 07 | after: `/rewind 2` puts the prompt back with its ranges |
| 08, 09 | after: the same error on the screen, and what the hook got; its exit code changed nothing |
| 10 | `/permissions` in the list of commands, as before |

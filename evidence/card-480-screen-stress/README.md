# The terminal under stress (card #480)

The built program in tmux 3.5a, 100x30 at first, with a stand-in model. `before/` is v0.8.200, `after/` this
change. Each `.txt` has an `.ansi` beside it with the colours. The status line is a command that prints its
values with tabs between them; the branch is `漢字/שלום-👩‍👩‍👧`.

| File | What was typed | What it shows |
|---|---|---|
| 01 | nothing | the status line: before, its tabs left the letters of the row above between the values |
| 02 | `!cat in/tabs.txt; printf 'a…'` | output with tabs: before, a row too long for the window, which pushed the frame of the prompt away and left a second footer |
| 03 | `!cat in/bytes.txt in/codes.txt; ls in` | broken UTF-8, sequences that clear the screen, set the title and the clipboard, and a file name with a title sequence and a tab. None is carried out; before, old letters show in the file name and the command stands below its output a second time |
| 04 | `!cat in/asia.txt in/right.txt in/joined.txt in/marks.txt` | East Asian, right-to-left, emoji with joiners, 30 marks on a letter |
| 05 | the window made 60x20 | the same, laid out again. The last emoji of a row is in pieces in both: tmux counts more cells for some of them than OnlyBash |
| 06 | `strange`, ← | the agent hub at 60x20: before, the first row of the logo is cut off |
| 07-08 | the window made 20x5, `hello` | before, the status line takes two rows and the prompt loses its frame |
| 09-10 | `slow 200` + enter, `next` | the same while a turn runs |
| 11 | esc, the window made 100x30 | the conversation after it |

## Speed and memory

The program on a pseudo terminal of a test script, 120x40. The machine had eight other jobs, so the time of a key says
more about them than about OnlyBash (`cat` in place of it: up to 105 ms); "work" is the processor time of the
program's process from the key to its picture.

| | before | after |
|---|---|---|
| first key after 20 new sizes, answer of 100,000 lines | 5,016 ms, 550 ms of work | 1,184 ms, 93 ms of work |
| second key | 5,004 ms, 612 ms of work | 92 ms, under 1 ms of work |
| first and second key after 20 new sizes, a line of 10 MB | 5,004 ms and 5,004 ms, 408 and 412 ms of work | 188 ms and 112 ms, 17 and 2 ms of work |

5,004 ms is where the script stops waiting, so the real time was longer.

Not slow before, and not changed (measured once each):

| | work a key | memory of the screen / the daemon, most |
|---|---|---|
| a command that prints 200 MB, while it runs | 2.5 ms | 31 / 38 MB |
| after a line of 10 MB of output | 1.2 ms | 31 / 38 MB |
| an answer of 100,000 lines, while it comes | 26.5 ms | 112 / 97 MB |
| 60 subagents at work | 32.1 ms | 39 / 57 MB |
| 5,002 entries, opened with `--continue` | 1.4 ms | 31 / 32 MB |
| after 200 random sizes during an answer | 4.9 ms | 33 / 33 MB |
| after an answer that is one line of 10 MB | 4.7 ms | 126 / 213 MB |

`TestStrangeTextEverywhere` puts 16 strange texts in about 20 places at four sizes and had 281 failures before.

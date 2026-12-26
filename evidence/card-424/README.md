# Answers drawn as Markdown (card #424)

The real binary in a tmux server of its own, with a temporary home and a
stand-in model on this computer that sends a fixed Markdown answer, seven bytes
at a time. `.txt` is the screen as read, `.ansi` the same with colours
(`cat` it). `before` is v0.8.191, the others are this change.

| File | Typed | Shows |
| --- | --- | --- |
| `01-before-100-columns`, `02-before-60-columns` | `show markdown`; the window made 60 wide | the marks as typed |
| `03-answer-100-columns-end`, `04-answer-100-columns-top` | `show markdown`; `PgUp` | headings, a framed table with wide characters, lists, a quote, code, a rule |
| `05-answer-60-columns` | the window made 60 wide | the same answer laid out again: a table cell and list items wrap |
| `06-table-while-it-streams`, `07-table-when-done` | `slow table` | finished rows in a closed frame while more come; the whole table |
| `08-transcript-view` | `Ctrl+O` | the answer as the model wrote it |
| `09-side-question` | `/btw show markdown aside` | a side question's answer |

# Wide tables go sideways (card #488, P138)

The built program in tmux at 60 and 100 columns, with a stand-in for the model that answers with a table of eight columns, one row of it
in wide characters. The wheel is sent as a terminal sends it: `CSI < 69` is `Shift` and the wheel down, `CSI < 67` the wheel to the right.

| File | Shows |
| --- | --- |
| `01-the-table-as-it-comes` | the table keeps its width, `›` at the edge |
| `02-shift-and-the-wheel-twice` | the first column stays, `‹` and `›` |
| `03-at-the-last-column` | the end |
| `04-ctrl-o-has-the-text-as-it-was-written` | `Ctrl+O`, as before |
| `05-with-the-variable-at-0` | `ONLYBASH_HORIZONTAL_SCROLL=0`, as before |

Marking and copying are in `internal/tui/table_slide_test.go`. Whether a terminal passes `Shift` and the wheel on was not tried in a real one.

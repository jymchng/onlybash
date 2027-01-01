# /rename in a session opened from the agents hub (card #544)

The real program with the stand-in model. Typed: `hello main talk`, `/rename MAIN-ONE`; a second session with
`onlybash --bg --name OTHER-TWO "hello other talk"`; then `←`, `↓`, `enter`, `/rename NEW-NAME`, `/compact`.
`.txt` is the screen, `.ansi` has the colours.

| File | Shows |
| --- | --- |
| 01 | OTHER-TWO opened, with its name on the input rule |
| 02 | after `/rename NEW-NAME`: the screen says so, and the input rule has the new name |
| 03 | `/compact` does not run on the conversation behind it, and says how to do it |
| 04 | the same at 60 columns |

`onlybash session list` before: `MAIN-ONE`, `OTHER-TWO`. After: `MAIN-ONE`, `NEW-NAME`. The terminal's title was `✓ NEW-NAME`.
Without this change the first conversation got the name, and the screen said nothing (the report in the card).

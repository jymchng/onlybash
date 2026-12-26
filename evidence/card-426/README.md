# Card #426: several skills in one message; /skill-doctor

The binary of this branch in tmux, with a stand-in model that answers with the skill texts it was
given. Three skills of the person: `write-tests`, `fix-issue`, `pdf-tools`. `.txt` is the plain
screen, `.ansi` the same with colours (`cat` it).

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `/skill-doctor` | nothing has run yet; the dearest skill first |
| 02 | `/write-tests /fix-issue 123` | both skills reached the model, each with `123` |
| 03 | `/skill-doctor` | the two uses are counted, the unused skill is first |
| 04 | the same at 60 columns | |
| 05 | `Enter` on `pdf-tools`, 60 columns | `/skills` opens on that skill |
| 06 | `onlybash -p /skill-doctor`, then `onlybash -p "/write-tests /fix-issue 123"` | the report as text; with `-p` only the first skill loads. The line break before `"user-invocable-only"` was put in after this run |

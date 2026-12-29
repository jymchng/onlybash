# Card 479: the clock is set an hour forward and back

The built program with `standin.py` (it comes with README-killed.md, pull request 738) as the model. For this test only it was built with an overlay of Go's `time` package that shifts
the wall clock, and not the monotonic one, by the seconds in a file. This computer's clock was not touched. `.txt` is the plain screen, `.ansi` the
same with colours.

| File | Shows |
| --- | --- |
| 80 | before: a scheduled prompt with a limit of 60 s, ended after 12 s |
| 81 | before: an answer of twelve seconds, `Pondered for 1h 0m` |
| 82 | now: the same schedule, completed |
| 83 | now: the same answer, `Pondered for 12s` |
| 84 | now: the clock goes back while a command runs |
| 85 | now: prompts of an hour later and of now, in their order after a restart |

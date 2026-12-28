# Card #483, number 5: what was cut has a name, and posted output is not lost

`walk.sh BIN part5.sh COLUMNS SHOTS` in a throwaway home, bypass mode, with `api.py` as the model: the branch in `100` and `60` (columns). `before-100`
is a build of dev that has neither this nor #702 (card #473). No request went to a real model.

| | Before | After |
| --- | --- | --- |
| 01 `seq 60000`, then the transcript view | "Error: tool result exceeded the output cap", though the command went well | the output, and under it how much is missing and which file has all of it |
| 02 the end of `/export talk.txt` | JSON in JSON, "29.0 KB more" | "89.7 KB more: the rest of stdout, …", and the same line about what the conversation does not have |
| 03 `!sleep 5; echo made by hand`, and at once `run: sleep 60` | the output is shown, the model never gets it | posted to the turn |
| 04, 05 `/exit`, then `onlybash stop ID` | | the turn is stopped before it reads the output |
| 06 `onlybash -c` | the output is gone | it is in the conversation |

That the output is lost with #702 alone shows the test "exit during a turn" in `internal/tui/shell_output_test.go`.

# Card 473: the output of a `!` command reaches the model once

The built program in tmux, a temporary home, no key, no network. A stand-in
model says which command output it has read so far. `.txt` is the plain screen,
`.ansi` the same with colours.

Typed in `before-100`, `after-100` and `after-60` (the number is the width):
`!sleep 3; echo built in 3 s`, and at once `run: sleep 6; echo tests pass`, which
starts a turn that calls bash.

| Folder | Shows |
| --- | --- |
| before-100 | OnlyBash 0.8.190. The output stands under the agent's own command, and the model has read none |
| after-100, after-60 | The output stands under its command, and the running turn reads it at its next tool boundary |
| left-60 | `respondToBashCommands: false`. `hello`, `!echo disk is 90% full`, `/clear`, `/resume ID`, `and now?`: the output came back with its conversation and is read |
| exit-100 | The same setting. `hello`, the same command, `/exit`, then `onlybash -c` and `and now?` |

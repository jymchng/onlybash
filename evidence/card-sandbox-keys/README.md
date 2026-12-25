# A secret that is replaced while a sandboxed command runs

The real binary in tmux with a stand-in model, an own home folder and `sandbox.mode`
`workspace-write`. The command waits; meanwhile `~/.onlybash/auth.json` and
`~/.claude/.credentials.json` are replaced by rename from outside, with the text
`RENEWED-LOGIN-SECRET`; then the command reads both. 100 columns, and 60 in 04.

* 01: before the change both new files are read.
* 02 and 04: after it they are not there, and `~/.onlybash` shows only what commands need.
* 03: a script of a skill in `~/.onlybash` still runs.

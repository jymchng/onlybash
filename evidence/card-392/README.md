# Settings for one conversation, and rules for one call

Taken on 2026-12-24 from a build of this branch, in tmux at 100x30 and 60x30. A
local stand-in answers in place of a model; home folder and project are temporary.
`NN-name.txt` is the screen as text, `.ansi` the same with colours (show it with
`cat`).

Started as `onlybash --settings '{"permissions":{"ask":["Bash(touch *)"],"deny":["Bash(curl *)","Skill(deploy)","Bash(command:rm *)"]},"availableModels":["standin-*"]}'`:

1. the start names the rule that can match nothing, and the form that works;
2. an `ask` rule asks;
3. a `deny` rule refuses and says where it is from;
4. `/permissions` lists the rules of the conversation.

`print.txt`: the same flag with `onlybash -p`, `--continue` and `--bg`. The line
`made a file` says that the command ran.

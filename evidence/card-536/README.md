# Card #536: a conversation in the background keeps its flags

The built program in tmux at 100 and 60 columns, against a stand-in model. The conversation "tidy" was started with
`onlybash --bg --name tidy --disallowed-tools "Bash(git push *)" --settings '{"permissions":{"deny":["WebFetch"]}}'`.

1. `onlybash attach tidy`: a line names the flags that it keeps.
2. `/permissions` there: both rules are shown.
3. `/resume` of an ordinary conversation: this terminal's own flags apply again.
4. `/resume tidy`: its flags are back.

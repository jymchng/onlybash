# Hooks on `Edit|Write` hear of what a command changed (card #504)

The built program in tmux with a stand-in model, in a throwaway home with one approved hook: a formatter on `PostToolUse`, `Edit|Write`.
The command writes `func  main() {}` with two spaces. The folder's name was replaced by `/tmp/demo`.

`before/` is version 0.8.190: the hook is approved, does not run, and a warning says to use the matcher `Bash`.
`after-100/` and `after-60/`: it runs, was told `main.go`, and the file has one space. The screen shows the change as the command
made it, before the formatter.

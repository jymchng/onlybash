# Skills of folders below, and skills with paths

The built program in tmux at 100 and 60 columns, with a stand-in model that
runs the command it is given and repeats the result that it got. The project
has a skill `deploy`, a skill `go-style` with `paths: "**/*.go"`, and
`apps/web` has skills `deploy` and `lint-css` of its own.

- 01: the `/` menu at the start has the project's `/deploy` only.
- 02: a command reads `apps/web/page.ts`: the model hears of the two skills there.
- 03: a command reads `main.go`: it hears of `go-style`.
- 04: the menu now has `/apps/web:deploy` too.
- 05: typed by the person, it runs.

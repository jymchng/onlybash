# Rules and instruction files of folders below

The built program in tmux at 100 and 60 columns, with a stand-in model that
runs the command it is given and repeats the result that it got. The project
has `web/CLAUDE.md` and a rule for `**/*.{ts,tsx}`.

- 01: a command reads `web/page.ts`: both load, and the model gets their text.
- 02: a second command names that file and one in a folder below it: nothing is
  sent again.
- 03: `/memory` lists the files that load when one is used.

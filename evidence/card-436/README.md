# Card 436: `PreSkillShellCommand`

The real binary of this branch in tmux, with a stand-in model that repeats what it read. The hook is the example of the public hooks page:
it refuses a command with `rm -rf` in it, and here ends with exit code 1 for any other. The commands are `echo fine`,
`echo 'rm -rf'` and `echo 'rm -rf' again`, so nothing can be deleted. Typed: `/hook-test /second`, two skills at once.

| File | Shows |
| --- | --- |
| 01 | one command of each skill is refused, the other runs although the hook failed; the model reads `[not run: …]` |
| 02 | the same at 60 columns |

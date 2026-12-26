# Card 436: `PreSkillShellCommand`

The real binary of this branch in tmux, with a stand-in model that repeats what it read. The hook is the example of the public hooks page:
it refuses a command with `rm -rf` in it, and here ends with exit code 1 for any other. The commands are `echo fine`,
`echo 'rm -rf'` and `echo 'rm -rf' again`, so nothing can be deleted. Typed: `/hook-test /second`, two skills at once.

| File | Shows |
| --- | --- |
| 01 | one command of each skill is refused, the other runs although the hook failed; the model reads `[not run: …]` |
| 02 | the same at 60 columns |

# Second part: 03 to 07

The same frame, with an MCP server that asks for a value, at 100 and 60 columns. The hooks are in the person's own settings.

- 03: an async `Stop` hook printed JSON after the first turn; the agent reads it with the next prompt.
- 04: `/add-dir`: the `DirectoryAdded` hook's message, which the idle agent answers.
- 05: an `Elicitation` hook answers the server; nobody is asked.
- 06, 07: the hook leaves this question to the person, who answers `main`; an `ElicitationResult` hook makes `team/main` of it.

Two more `Stop` hooks printed a `terminalSequence`. In the bytes that the program wrote, the notification (OSC 777, wrapped for tmux) is
there, and the title with a clipboard command (OSC 52) behind it is not, as a whole.

# Card #404: http and async hooks

The branch's program with the stand-in model and a small local web server, in a temporary home
folder. `~/.onlybash/settings.json` has two `PreToolUse` hooks on `Bash`: one of type `http`, which
answers "deny" for a command with `deploy` in it, and an `async` command that sleeps for three
seconds and then writes the file `async-ran`.

| File (100 and 60 columns) | Typed | What it shows |
| --- | --- | --- |
| 01, 05 | | two hooks wait for approval |
| 02, 06 | `/hooks`, Enter | what an approval covers: the URL, the headers' names, the variable they may hold |
| 03, 07 | `run: echo deploy`, after the approval | the server refused it |
| 04, 08 | `run: echo two`, the server stopped | a warning, and the command runs |
| 09 | `-p "run: echo three"`, the server stopped | the same warning on stderr; what the server was sent; the async hook's file |

## More events and `updatedToolOutput`

The same, with other hooks: `InstructionsLoaded` and `PostCompact` write down their input, a
`PostToolUse` hook answers with `updatedToolOutput`, a `UserPromptExpansion` hook refuses `/deploy`,
and one is for `CwdChanged`. The project has a `CLAUDE.md` that imports `more.md`.

| File (100 and 60 columns) | Typed | What it shows |
| --- | --- | --- |
| 10, 14 | `/hooks`, Enter | the hooks wait for approval; `CwdChanged` never happens and says so |
| 11, 15 | `run: echo key-1234`, after the approval | you see the output, the model (it repeats what it got) `[redacted]` |
| 12, 16 | `/deploy now` | the hook refused the command |
| 13, 17 | `/compact` | the conversation is compacted |
| 18 | | what the hooks were sent: both files as the conversation starts, then the summary |

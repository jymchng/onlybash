# Card #401: the system prompt and subagents from a file or a flag

A stand-in model and a home folder of its own (`/tmp/ob-401/w/home`). Before: commit a083afdf.
After: this branch. The project has its own agent file `reviewer`; `agents.json` defines
`reviewer` (with `maxTurns`, which does nothing here) and `debugger`.

| File | Typed | Shows |
| --- | --- | --- |
| 01 before, 02 after | the new options, and a misspelt one | before: each ends with the list of all options (cut here after some lines); after: one reason |
| 03 (100 columns), 05 (60) | `onlybash --agents '…' --append-system-prompt-file style.md --autocompact 200k` | the field without effect is named at the start |
| 04, 06 | `@re` | the agent of the option, in place of the project's file |
| 07 | nothing | the same after the window went from 60 to 100 columns |
| 08 | `onlybash -p --agents agents.json --append-system-prompt-file style.md --output-format stream-json --verbose hi` | the warning, the agents in the `init` line, the answer |

Not on these screens: how the texts are joined and that the 200,000 tokens are in the task
(`cmd/onlybash/prompt_files_test.go`).

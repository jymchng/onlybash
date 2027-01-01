# Instruction files that are links

Seen on the screen of Claude Code 2.1.355 on 1 January 2027, in a throwaway configuration
folder and a throwaway project.

| What was a link | What Claude Code did |
| --- | --- |
| `CLAUDE.md` of the configuration folder, full path to a file elsewhere | loaded; `/memory` shows it as "User instructions", "Saved in" the path of the link |
| a file in the folder's `rules`, full path | loaded; `/memory` shows the path that the link leads to |
| a folder in `rules`, full path | its files are loaded, shown by the path that the link leads to |
| a link to nothing and a link to itself in `rules` | nothing is said about them |
| the project's `CLAUDE.md`, full path to a file outside the project | loaded, "Checked in at ./CLAUDE.md"; no question |
| a file in the project's `.claude/rules`, full path to a file outside | the question "Allow external CLAUDE.md file imports?" names it at the start; after "No" it is not loaded |

`/context` counted four files: the three of the person and the project's `CLAUDE.md`.

OnlyBash does the same for the person's own files, and names the links that it does not follow.
For a project's files it is stricter: see "Links" under
[Project memory](../../docs/configuration.md#project-memory).

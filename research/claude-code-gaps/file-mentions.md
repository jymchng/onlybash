# `@file` in a prompt

Date: 2026-12-24, for card #287. Sources: Claude Code's public documentation
(`https://code.claude.com/docs/en/`: common-workflows, env-vars, permissions)
and its changelog. The installed Claude Code was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| The content goes along "when it fits the Read tool's token limit, 25,000 tokens by default"; no text file over 256 KB | The same limit, estimated at 4 bytes a token (100,000 bytes), so 256 KB is never reached. `CLAUDE_CODE_FILE_READ_MAX_OUTPUT_TOKENS` is not read |
| A folder gives a listing, not contents | The same; at most 200 names |
| Paths relative or absolute, several in a message; the first 100 are looked up | The same |
| A file that a `Read` deny rule matches is not included, also through a link and in a folder's listing | The same, and it is said |
| Some links that lead outside the project are left out; a `Read` allow rule for the target attaches them | All of them are, with the same way out |
| A path outside the project: nothing is said | Only with the full path typed by the person (PRD-073, section 2), an added folder or an allow rule. A command-line argument may come from a script, so there the second and third only |
| `CLAUDE_CODE_DISABLE_FILE_MENTIONS=1` sends the paths with a note; ignored in project and local settings | `ONLYBASH_DISABLE_FILE_MENTIONS`, by the naming rule of docs/env-vars.md |
| `@file#10-12` attaches those lines | Not done |
| CLAUDE.md files of the mentioned file's folders are added | Not done |
| Pictures, PDF files, notebooks | [pdf-and-notebooks.md](pdf-and-notebooks.md) |
| `PreToolUse` hooks do not run for a mention | The same |
| Pasted text, piped text: nothing is said | They bring nothing |

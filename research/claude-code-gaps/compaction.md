# What stays after a summary in Claude Code

Read on 2026-12-28 in the public documentation: `context-window` ("What survives
compaction"), `how-claude-code-works`, `headless`, and the changelog. Card #469.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| The plan written in plan mode is loaded again | The approved plan stays word for word, since card #469 |
| Skills that were used come back, up to a limit for each and for all, the oldest dropped first | The same, since card #469 |
| Background commands and subagents go on, and the model is reminded which | The same, since card #469 |
| A "Compact Instructions" section in `CLAUDE.md`, or `/compact` with a focus | Both, the section since card #469 |
| `/compact` as the prompt of `-p` | Since card #469 |
| System prompt, output style, `CLAUDE.md`, rules, memory, list of skills | Not part of what is summarised |
| Paths of up to five of the files changed last | The same, since card #483 |
| Automatic compaction stops with an error when the context is full again right after each of a few summaries | The same after three, since card #483 |

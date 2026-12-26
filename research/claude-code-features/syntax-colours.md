# Colours of code in Claude Code

From the public documentation and changelog of Claude Code only
(code.claude.com/docs: settings, environment variables, terminal
configuration), read in December 2026.

| Claude Code | OnlyBash (card #441) |
| --- | --- |
| Code blocks, diffs and file previews are coloured by language | code blocks in answers and `/diff`; the lines under a finished edit stay dim |
| `syntaxHighlightingDisabled` turns it off everywhere | the same |
| `CLAUDE_CODE_SYNTAX_HIGHLIGHT=false` turns it off in diffs | not read |
| `Ctrl+T` in `/theme` switches it for code blocks | no; the setting does it |
| The changelog names highlight.js, and fixes for freezes with very long lines and strings that never end | a scanner by hand, one pass over a line; `TestMarkdownLongLinesCost` has such lines |

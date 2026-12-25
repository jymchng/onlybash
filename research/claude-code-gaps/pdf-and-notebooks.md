# PDF files and notebooks (card P17)

Date: 2026-12-25. Sources: Claude Code's public documentation (tools-reference,
"Read tool behavior"; errors, "PDF errors") and its changelog. The installed
Claude Code was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| Short PDF files are read whole; over 10 pages in ranges, `pages` `"1-5"`, up to 20 at a time | The same, in `view_image`. Whole only with the Anthropic API; elsewhere the pages are drawn |
| Ranges are drawn by `pdftoppm`; without it the read fails with "pdftoppm is not installed" | The same |
| A list such as "6,9,15" is an error that asks for separate reads | The same |
| `@paper.pdf` over 10 pages gives a reference, with "page count unknown" when it is | The same |
| At most 100 pages and 20 MB | Whole at most 10 pages and 3,750,000 bytes; 100 MB for a file that pages are taken from |
| A refused PDF no longer blocks the conversation | It is left out with a sentence; pictures beside it stay |
| Notebooks give all cells with outputs and pictures; over 256 KB of cells or the token limit it is an error, then `offset` and `limit` take a range of cells; files up to 100 MB | The same, with the tool output limit instead of 256 KB |
| Large pictures are made smaller | Refused, with advice (PRD-073) |

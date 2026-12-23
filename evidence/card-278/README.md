# Card #278: `@path` in CLAUDE.md

tmux, a stand-in model on this machine, a temporary home. Before: a1a4e9b (dev). After: 42ec6bb.
Each screen is there as text (`.txt`) and with colours (`.ansi`, shown by `cat`). 100 columns, or 60 where the name says so.

The project's `CLAUDE.md`:

```text
See @AGENTS.md and @docs/rules.md.
<!-- for maintainers -->
- @~/.claude/mine.md
- @docs/link.md        (a link to ../elsewhere/key.md, outside the project)
- @docs/gone.md        (does not exist)
End of CLAUDE.md.
```

| File | Typed | Shows |
| --- | --- | --- |
| 01-before-instructions | `y` to the folder question, `hello` | what the model got: no imported file, and the comment |
| 02-before-memory | `/memory` | no word about the imports |
| 03-question-at-start | `y` to the folder question | the question about files from outside, the link with its real target |
| 04-instructions-after-no | `n`, `hello` | what the model got: `docs/rules.md` once, no comment, nothing from outside |
| 05-memory, 06-memory-60 | `/memory`, Down; then the window made narrower | each import, and why one was not loaded |
| 07-context-60 | `/context` | the imports of the last task |
| 08-onlybash-trust-60 | `onlybash trust`, `y` | the question again after a no |
| 09-print-with-deny-rule | `onlybash -p hello`, with the rule `Read(//**/elsewhere/**)` denied | the warning on stderr: the rule holds after a yes |
| 10-instructions-after-yes | the same run | what the model got: `mine.md` too, the linked file not |

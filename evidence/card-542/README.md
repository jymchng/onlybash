# Card #542: instruction files that are links

Real binary in tmux at 100 and 60 columns, temporary home `/tmp/ob-542/home`, local stand-in
model. "Before" is the released v0.8.221, "after" is this branch. `.txt` is plain, `.ansi` has
the colours. Typed each time: `hello there` (`message`), then `/memory` (`memory`); `cli` has
`onlybash config check` and `onlybash -p hello`.

| Files | Home folder | Shows |
| --- | --- | --- |
| `01-before-own-*` | `~/.claude/CLAUDE.md` and `~/.codex/AGENTS.md` lead to `~/AGENTS.md` by its full path; in `~/.claude/rules` a file and a folder are links to `/tmp/ob-542/dotfiles` | four files are not loaded |
| `02-after-own-*` | the same | all are loaded, nothing is said; the folder's rule is listed |
| `03-after-refused-*` | rules that lead through a link of the project out of it, in a circle, to `/dev/zero`, nowhere, to a file that everybody may write; the project's `CLAUDE.md` leads out of it | each is named with its reason |

With a real model (`gpt-6-luna`, `-p`, a rule that is only in the linked file: "the harbour
word is PELICAN-77"): v0.8.221 answers `unknown`, this branch `PELICAN-77`.

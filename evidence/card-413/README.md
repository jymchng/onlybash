# Card #413: an ask rule asks in bypassPermissions mode

The branch's program with the stand-in model, in a temporary home folder. The project's
committed `.onlybash/settings.json` holds `{"permissions":{"ask":["Bash(git push *)"]}}`, and
OnlyBash was started with `--permission-mode bypassPermissions`.

| File (100 and 60 columns) | Typed | What it shows |
| --- | --- | --- |
| 01, 06 | `run: git push --dry-run origin main` | the question |
| 02, 07 | Esc | nothing was run |
| 03, 08 | `run: echo first && git push --dry-run origin main` | a line with the command in it asks too |
| 04, 09 | Enter (Yes) | it ran (git says that the folder is no repository) |
| 05, 10 | `run: touch other.txt; ls` | what no rule names runs at once |
| 11 | the same with `-p` | refused with the name of the rule; another command runs |

The second part, in auto mode, with `"ask":["Bash(cat *)","Read(.env)"]`: commands that only read.

| File (100 and 60 columns) | Typed | What it shows |
| --- | --- | --- |
| 12, 16 | `run: cat .env` | the question |
| 13, 17 | `run: ls && cat main.go` | a line with the command in it asks; "don't ask again" is for `cat` |
| 14, 18 | the same again, after that answer | it runs |
| 15, 19 | `run: ls -a` | no rule names it, so it runs |
| 20 | `-p "run: cat .env"` in three modes, `-p "run: ls"` | refused with the name of the rule; `ls` runs |

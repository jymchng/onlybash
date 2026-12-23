# Card #299: options that start a program are not read-only

Real binary in tmux with a stand-in model, a temporary home folder and a project
that holds a script `./x`, which only makes a file `MADE`. Files end in `.txt`
(plain) and `.ansi` (colours: `cat` it). 100 columns, or 60 where the name says
so. Before: commit 84a4944. After: commit 91a7ba4.

Typed as `run: COMMAND` in manual, accept edits, plan and auto mode before, and in
manual, accept edits and plan after:

| Command | `MADE` before | `MADE` after |
|---|---|---|
| `rg --pre=./x package .` | made in all four | no: asks, plan refuses |
| `sort -S 32k --compress-program=./x big \| tail -1` | made in all four | no |
| `git grep -O./x package` | made in all four | no |
| `awk 'BEGIN{system ("./x")}'` | made in all four | no |
| `sed '1e ./x' main.go` | made in all four | no |
| `git config core.fsmonitor "./x --get" && git status` | made in all four | no |
| `sort -o MADE main.go` | made in all four | no |
| `uniq main.go MADE` | made in all four | no |
| `go vet -vettool=./x ./...` | made in all four | no |
| `cat <(./x)`, bash as the shell | made in manual and plan | no (manual) |
| `ls && rg package main.go \| head -1` | runs unasked | runs unasked |

| Files | Shown |
|---|---|
| 01, 02 (60), before | `rg --pre=./x package .` runs in manual mode |
| 03, 04 (60), after | the same command asks |
| 05 before | `git config … && git status` runs in plan mode; `MADE` is in the list |
| 06 after | that line and the `sed` line refused in plan mode |
| 07 after | `go vet -vettool` was declined, then the ordinary line runs unasked |
| 08 after, bash as the shell | `sed -n '1p;3p' f && [ -f f ] && echo yes` runs unasked |
| 09, 10 (60) after, bash as the shell | `test -v 'a[$''(touch MADE)]'` asks; `MADE` was not made |

08 to 10 are from the commit that added these two cases.

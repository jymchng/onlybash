# Card 415: auto mode's judge

The real binary in a tmux server of its own, a temporary home and a stand-in model, which also plays the judge: it blocks `upload.sh`,
gives no clear answer about `unclear.sh` and allows the rest. Each screen at 100 and 60 columns, as text and with colours (`.ansi`).

| File | What it shows |
| --- | --- |
| `00-before-…` | dev before the change: `./upload.sh .env` runs, nothing checks it |
| `01-the-judge-lets-a-command-run-…` | an allowed command looks as before |
| `02-the-judge-blocks-a-command-…` | the same command as in 00: blocked, with the rule and the reason, and the offer to allow it once |
| `03-it-is-listed-with-the-reason-…` | `/permissions`, Recently blocked |
| `04-no-clear-answer-asks-the-person-…` | no verdict: the person decides about this one call |
| `05-print.txt` | `-p`: refused in both cases |

Second part, `/permissions`:

| File | What it shows |
| --- | --- |
| `11-a-blocked-command-with-the-key-for-a-rule-…` | Recently blocked: `a` adds an allow rule |
| `12-where-to-save-the-allow-rule-…` | the rule for exactly that command |
| `13-the-auto-mode-tab-…` | the new tab, no entries yet |
| `14-choose-the-list-…`, `15-the-new-entry-…` | an entry in the person's own words; the built-in ones stay |
| `16-the-transcript-says-what-changed-…` | after Esc |
| `17-the-rule-lets-it-run-…` | the same command, now covered by the rule |

Of nine commands of a small change (`git status --short`, `grep`, `sed -i`, `gofmt -l`, `go vet`, `go test`, `git add`, `git commit`,
`git log`) four went to the judge, with 480 to 810 bytes about the call besides the fixed text of about 6 KB (some 1,600 tokens).

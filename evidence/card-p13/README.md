# Card P13: `/loop` and reminders

The real program in tmux with a stand-in model, at 100 and 60 columns, as plain text
(`.txt`) and with colours (`.ansi`). Before, `/loop` was an unknown command.

| Screen | What it shows |
|---|---|
| `01-*` | `/loop` in the menu |
| `02-*` | without an interval: the footer has the time of the next turn |
| `03-*` | a minute later that turn came by itself, and set the next one |
| `04-*` | resized to 60 columns |
| `05-*` | Esc on the empty prompt ended it |
| `06-*` | `/loop 1m …`; Esc does not end this one |
| `07-*` | its turn came |
| `08-*` | the model lists the reminders |
| `09-*` | the conversation is closed: the schedule is kept |
| `10-*` | resumed two minutes later: nothing was made up for, and it goes on |
| `11-*` | with `ONLYBASH_DISABLE_CRON=1` |

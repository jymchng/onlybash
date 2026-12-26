# Card 445: `bin/` and monitors of plugins, plugins installed elsewhere

The real binary of this branch in tmux at 100 and 60 columns, with a stand-in model that repeats what it read. The plugin `logs` has the
program `bin/count-notes` and a monitor with `tail -F` on the project's `app.log`. The conversation is open before the plugin is there.

| File | What was done | Shows |
| --- | --- | --- |
| 01 | `onlybash plugin install` in a second window | the review names the monitor's command and the program |
| 02 | `hello again` in the open conversation | it says that the plugin is there; the monitor starts; `1 monitor` in the footer |
| 03 | `run: count-notes; ls app.log` | a program of a plugin is asked about |
| 04 | yes; then two lines are appended to `app.log`, one with colours | the idle agent reads both, marked as data and without the escape codes |
| 05 | `/tasks` | the monitor in the list |
| 06 | `enter` | its page with what it printed |

Afterwards the script ended the daemon with `kill -9`: the `tail` was gone a second later, in both runs.

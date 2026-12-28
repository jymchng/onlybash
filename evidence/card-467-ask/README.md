# Card #467, fourth part: `sandbox.filesystem.ask`

The program in tmux at 100 and 60 columns with a stand-in model on this machine. The person's
settings close `~/Notes`, and `~/Reports` for writing, with a reason and `yesLasts: "session"`. The
project's `settings.json` closes `./dist` with the reason "SAY YES" and has `allowWrite: ["~/Reports"]`.

| Files | What was typed | What they show |
| --- | --- | --- |
| `ask-01` | a command reads `~/Notes/a.txt` | "Permission denied", and after the turn the note |
| `ask-02` | `ctrl+x o` | allowed for the session, and the agent is told |
| `ask-03` | the same command | it reads the file |
| `ask-04` | a command writes to `~/Reports` | closed for writing, the person's reason, and no "always". The project's `allowWrite` opened nothing |
| `ask-05` | a command reads `dist/a` | closed by the project; its reason is not shown |
| `ask-06` | `/clear`, the first command again, `ctrl+x y` | another conversation asks again; "always" saved the rule |
| `ask-07` | `onlybash -p`, then `onlybash sandbox -- ls ~/Notes` | nobody is asked, and the result names the settings file |

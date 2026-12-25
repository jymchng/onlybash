# Card P22, part 4: workflows of plugins, /deep-research, ultracode

The real binary in tmux at 100 and 60 columns, with a home and project made for it in `/var/tmp/demo` and a stand-in for the model on this
machine. Its answers are fixed, so `/deep-research` shows the way of a run here, not the quality of a report: no page was read.

| File | Typed | What to see |
| --- | --- | --- |
| 01 | `onlybash plugin install /var/tmp/acme`, `y` | the review names the plugin's workflow |
| 02 to 04 | `ultracode: audit …`, alt+w, Enter | the footer says what the word does; skipped, it is a plain prompt |
| 05 | the same prompt, Enter | the model writes a workflow, and the question before it |
| 06, 07 | `/effort ultracode`, `audit issues 12 and 13` | a workflow without being asked; `ultracode` stays in the footer |
| 08 | `/effort ultracode off` | off again |
| 09, 10 | `/acme`, `/acme:audit [12, 13]` | the plugin's command and its question |
| 11, 12 | `/deep-res`, `/deep-research …` | in the menu, and its question |
| 13 to 15 | ↓, Enter | phases, the result with one claim left out, the conversation |

# Card P27: the built-in subagents Explore and Plan

The real binary in tmux at 100 and 60 columns, home and project in `/var/tmp/demo`. A stand-in with fixed answers takes the
model's place, so this shows how the agents are started and how they answer, not when a real model chooses them.

| File | Typed | What to see |
| --- | --- | --- |
| 01 | `@` | both agents are offered |
| 02, 03 | `/effort high`, `where does the program start?` | Explore works in the panel, then its answer comes back |
| 04 | `plan a flag --verbose, at low effort` | Plan at work |

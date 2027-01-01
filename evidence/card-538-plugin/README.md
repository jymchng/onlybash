# `onlybash plugin validate` names an entry that never loads (card #538)

A plugin whose `plugin.json` has `"commands": ["./go.md", "./x.txt"]`. `before.txt`: `dev` at d6a1921aa, where `x.txt` became the
command `/pl:x.txt` and `--strict` was no flag. `after.txt`: this branch. Nothing here depends on the width of the window.

# What a skill's `allowed-tools` allows

`walk.sh` with the stand-in model (no key, no network), manual mode. The skill `/release` has
`allowed-tools: Bash(touch *)` and has the agent run `touch released.txt`.

- `before-100.txt`: the agent's command is asked about, though the skill lists it.
- `after-100`, `after-60`: it runs without a question (01); the same kind of command in the next turn is
  asked about again (02). 03: `config check` names the rule `Bash(rm *) now`, and 11 MB on stdin end
  with an error that says what to do.

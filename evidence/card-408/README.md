# Card #408: env and hooks for one conversation

The branch's program with the stand-in model, in a temporary home folder with no hooks of its own.
It is started with `--settings one.json`:

```json
{"env":{"STAGE":"test","API_TOKEN":"only-here"},
 "hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"if grep -q deploy; then echo \"no deploys to $STAGE\" >&2; exit 2; fi"}]}]}}
```

| File (100 and 60 columns) | Typed | What it shows |
| --- | --- | --- |
| 01, 05 | `/hooks`, Enter | the hook counts without an approval |
| 02, 06 | `run: echo stage $STAGE, token $API_TOKEN` | a command gets the variables |
| 03, 07 | `run: echo deploy` | the hook refuses, and has the variable too |
| 04, 08 | `run: onlybash -p hello --settings ../one.json` | a command of the agent cannot start a conversation with them |
| 09 | `-p` in a terminal | without `--settings` nothing of it is there; with it the variable is; a variable that OnlyBash reads is refused |

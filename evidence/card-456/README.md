# Card #456: hooks that refuse, stop, or ask for one more thing

`after-100/` and `after-60/`: this change on dev 13394fe9. `before-100/`: the same walk with the old internal/hooks and
internal/runtime/hooks.go. Stand-in model, throwaway home. The two hooks were approved with `onlybash hooks approve --user --hash`.

The `PreToolUse` hook prints a `deny` and ends with 1 for a command with `secrets`, and `{"continue": false, "stopReason": …}` for one
with `budget`. The `Stop` hook prints `additionalContext` once, after the prompt `finish`.

| Typed | Before | After |
| --- | --- | --- |
| `run: cat secrets.txt` | 01: the command ran, the refusal was lost | 01: refused, with the hook's reason |
| `run: echo budget` | 02: refused, and the agent went on | 02: the turn ended with the reason |
| `finish` | 03: the turn ended, the text was lost | 03: the agent went on with the text |

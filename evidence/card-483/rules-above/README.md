# Card #483, number 6: a rule with paths in a folder above the project

`walk.sh BIN part6.sh COLUMNS SHOTS` in a throwaway home: `/tmp/demo/.claude/rules/go.md` is for `**/*.go`, the program starts in `/tmp/demo/proj`. The
branch in `100` and `60` (columns); `before-100` is a build of dev that has another part of this card (number 2) but not this one. `api.py` is the model.

| | Before | After |
| --- | --- | --- |
| 01 the start | nobody asks about the rule | asks about files from outside, and names "a rule of /tmp/demo"; answered with yes |
| 02 `cat src/a.go` | nothing loads | `Loaded ../.claude/rules/go.md` |
| 03 its text in the next request | not there | there |
| 04 `/memory` | not named | "with the files it is for" |

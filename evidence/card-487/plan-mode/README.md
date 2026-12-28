# Commands in plan mode (card #487, P132)

Captures of the built program in tmux at 100 and 60 columns, in a throwaway home, against the stand-in model `../api.py`, which also answers as the judge. `before-*` is version 0.8.190, `after-*` a local build that has all four pull requests of card #487 (so the note names `ctrl+x d`). Made with `../walk.sh BIN plan.sh|plan-asks.sh|dontask.sh COLUMNS SHOTS`.

1. `make test`: refused before, runs now after the judge's yes.
2. `sed -i` on a file of the project: refused, and the judge was not asked.
3. `make tidy`, which writes a file: the judge's no with its reason, and the note.
4. `ctrl+x o` allows it once; it then runs and changes `notes.txt`. 4b to 4d: `/rewind` puts the file back.
5. With `useAutoModeDuringPlan: false` the person is asked. 6. After the yes.
7. `--permission-mode dontAsk`, then `/plan` before the first prompt: refused, without asking the judge.
8. `-p --permission-mode plan`: refused as before (counted lines of the stream).

No real model was asked: the verdicts are the stand-in's.

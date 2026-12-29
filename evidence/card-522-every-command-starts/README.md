# Card #522: every command and every screen is started

From `ONLYBASH_E2E_SHOTS=FOLDER go test -tags e2e -run TestEvery ./test/e2e`: the built program in tmux with a
throwaway home and a stand-in model, 100x30 and 60x20. `.ansi` has the colours.

| File | What it shows |
| --- | --- |
| red-v0.8.210.txt | The same tests on v0.8.210: `attach` and `agents` crash, and the smaller faults |
| green-and-the-list.txt | This branch: the commands that were walked, and the times on a busy machine with two processors |
| 01, 02 | `onlybash` |
| 03, 04 | `onlybash attach review` |
| 05, 06 | `onlybash attach lab:there`, a session on a host |
| 07, 08 | `onlybash agents` |
| 09 | `onlybash --resume` (at 60 columns it shows only a cut path of the test's folder, so it is left out) |
| 10, 11 | `onlybash --continue` |
| 12, 13 | `/reload-plugins`: it ended in `%!(EXTRA int=0)` |
| 14, 15 | `/terminal-setup`: it showed `\n` where lines break |

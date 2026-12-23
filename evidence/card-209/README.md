# Cards #209 and #233: an update with a conversation open and a turn running

Real binaries in tmux with the stand-in model. 0.8.161 is the released program.
0.8.209 and 0.8.210 are this branch, built twice under made-up version numbers;
a local server stood in for the releases page. `.txt` is the plain screen,
`.ansi` the same with colours (`cat` it).

Typed in terminal 1: `hello`, then `run: sleep 25; echo it finished >
result.txt; echo it finished`. Three seconds later `onlybash update` in
terminal 2. Half a minute later `are you there` in terminal 1; then terminal 1
is closed, `onlybash --continue` is started and `and now` typed.

| File | Shows |
| --- | --- |
| 01 to 07 | from 0.8.161: the update is still done by the old program. It ends the running turn, says that the daemon did not exit, and the open terminal cannot reach the new daemon. `--continue` has the whole conversation |
| 08 to 14 | from this branch: the turn finishes, then the daemon switches, and the open terminal goes on |
| 15, 16 | from 0.8.161 with the program replaced as this branch's `install.sh` does it, and a second terminal opened while the turn runs: the turn finishes, then both terminals are on the new daemon |
| 17 | a damaged `daemon/state.json` (cut in half): `onlybash`, `onlybash daemon new-state`, `onlybash -p "hello again"` |
| 18 | a state file of a newer format, 60 columns: neither command changes it |

07, 14 and 18 are 60 columns wide, the others 100.

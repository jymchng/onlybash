# What the report of card #477 named as not checked (card #490)

The built program with a stand-in model (`st.py`). Each script has its output beside it.

| Point | Result |
|---|---|
| Damaged pictures | mended: a PNG that is cut off or has a wrong checksum went to the provider. `walk.txt`: "Not read cut.png", and no picture in the request |
| `--no-session-persistence` | mended: `state.json` had the prompt for up to 5 seconds more. `walk.txt`: "nowhere" a second after the command |
| `/peers` | mended: conversations of `-p` that ended are there on purpose, but all were called `onlybash-cli`. `01`: what was asked last names them |
| A worktree with another session's work | right: `02` it is kept, and says why; `onlybash rm` never removes a folder |
| `/rewind` after `/resume` without checkpoints | right: `03` and `rewind.txt`. Files that the other conversation changed stay, and so does the permission mode |
| `@` on links that lead out of the project | right: `links-and-results.txt`. Not read; a `Read` rule for the file it leads to allows it, one for the link does not |
| Structured output with background work | right: `links-and-results.txt`, whether the result comes before or after the subagent's answer |

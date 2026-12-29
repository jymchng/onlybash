# A conversation on another computer, in a terminal here (card #498)

`onlybash attach gpu:same`, where `gpu` is a container with an SSH server and a
throwaway key. The conversation's folder exists on both computers under the same
path. `where.txt` says "here" on this computer and "there" on the host.
`bench.sh` starts it all, `a.sh` holds the steps, `st.py` is the stand-in model.

| File | Shows |
|---|---|
| `before-01` | `!cat where.txt` ran on this computer ("here"), and the model got the output as the host's |
| `before-02` | `/memory` offered this computer's files |
| `01`, `02` | `!` runs nothing and says why. `/memory` in the captures still has its older, shorter refusal; it now names the host too |

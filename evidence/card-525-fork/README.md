# Card #525: `/fork` when git does not answer (PR #963)

`bench.sh fork.sh`: a repository with the stand-in model `st.py`; `git` is a
script that sleeps for a minute while the file `slow` exists. 100 and 60 columns.

| Capture | What it shows |
|---|---|
| `01-while-it-waits` | "Copying the conversation…" on the right, above the prompt |
| `02-git-too-slow` | after 15 seconds: why, and the command to type again |
| `03-again` | git answers again, and the copy runs |

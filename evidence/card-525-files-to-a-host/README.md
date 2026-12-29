# Card #525: pictures and files for a conversation on another computer

`bench.sh files.sh`: "the other computer" is a second OnlyBash on this machine
with a home and a token of its own; both have the stand-in model `st.py`, which
sees no pictures but repeats the end of the prompt. `xclip` is a script that has
a picture. 100 and 60 columns. `HB` is the program there.

| Capture | What it shows |
|---|---|
| `01-picture-pasted` | ctrl+v in `gpu:demo` puts the picture into the prompt |
| `02-picture-and-file-sent` | both are sent; the agent gets the path that the file has there |
| `03-the-agent-reads-it` | a command there reads the file |
| `older-01`, `older-02` | the other computer has v0.8.190: the picture is refused, the file stays, and OnlyBash says so |

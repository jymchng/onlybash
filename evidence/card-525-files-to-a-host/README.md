# Card #525: pictures and files for a conversation on another computer

`bench.sh files.sh`: "the other computer" is a second OnlyBash on this machine
with a home and a token of its own; both have the stand-in model `st.py`, which
sees no pictures but repeats the end of the prompt. `xclip` is a script that has
a picture. 100 and 60 columns. `HB` is the program there.

| Capture | What it shows |
|---|---|
| `01-picture-pasted` | ctrl+v in `gpu:demo` puts the picture into the prompt |
| `02-the-file-before-enter` | a dropped file is a mark in the prompt, with its full path above; nothing is sent yet |
| `03-picture-and-file-sent` | Enter: both are sent; the agent gets the path that the file has there |
| `04-the-agent-reads-it` | a command there reads the file |
| `05-a-link-says-where-it-leads` | the mark of a link names the file behind it |
| `06-a-deny-rule-keeps-it-here` | `Read(./secrets/**)` is denied here: no mark, and the reason |
| `07-system-files-stay-here` | `/proc/self/environ`: no mark, and the reason |
| `08-changed-after-it-was-shown` | the file was written to between its mark and Enter: it stays |
| `09-a-typed-path-is-text` | a typed path of a file that exists here goes out as text |
| `10-onlybashs-own-files-stay-here` | `settings.json` of OnlyBash's folder: no mark, and the reason |
| `11-with-the-sandbox-on-a-private-key-stays-here` | `~/.ssh/id_rsa` has no mark, `~/.ssh/id_rsa.pub` has one |
| `older-01`, `older-03` | the other computer has v0.8.190: the picture is refused, the file stays, and OnlyBash says so |

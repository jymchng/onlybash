# Card #514: a server that is behind refuses early

`waiting.txt` and `done.txt`: the built program in tmux, `onlybash -p 'Hello'`
against a server whose prompts were refused with `503 overloaded` for 14 s by a
stand-in before it. The command asked ten times, said after 10 s that it waits, and
got its answer. The server launched one task.

Under real load (see `../card-514-fewer-questions`): 1,000 prompts in the same
moment gave 560 to 793 refusals. Every prompt was carried out in the end, none
twice.

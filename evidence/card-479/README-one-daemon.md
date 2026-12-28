# Card 479: one daemon for a home, builds of different age, the network, small machines

The built program in tmux with `standin.py` and `net.py` as the model, a proxy
or a server that answers pages. Everything on 127.0.0.1 or in a network namespace of its own; no key. `.txt` is the plain screen,
`.ansi` the same with colours.

| File | Shows |
| --- | --- |
| 50 | the daemon does not answer for 6 s (SIGSTOP): a second client says so, waits, and uses it |
| 51 | it never answers: the message after 20 s, and `onlybash restart` |
| 52 | after the `kill -9` of that message the open client goes on |
| 53 | `daemon.lock` deleted and `control.key` damaged while the daemon runs |
| 55, 56 | a client of v0.8.180 with today's daemon; today's client after that daemon was killed |
| 57 | today's client with a daemon of v0.8.180 |
| 60, 61 | the network goes in the middle of an answer and comes back |
| 62 to 67 | a sign-in page, a proxy that answers one, a proxy that refuses, two wrong certificates, a 502 page |
| 68 | DNS that never answers, the end after 223 s of attempts |
| 70 | a command wants more memory than the control group has |
| 71 | four clients with `ulimit -n 64` |
| 72, 73 | the home folder read-only while a conversation runs, and writable again (git's words in 72 are gone with pull request 757) |
| 74 | a fifth of a processor, with two busy loops |

# Card #322: sessions on other machines say what is going on

Before: dev at `d1f38b8f`. After: this branch. 2026-12-24, tmux, 100 columns
(files with `60-columns`: 60). Model: a local stand-in. The other machine
"box" is a second home folder behind a local stand-in for `ssh` with a round
trip of 150 ms: no real machine, no network. `.ansi` files have the colours.

Typed: in a first terminal, a prompt that makes the model call `spawn_session
{name: "scout", host: "box", …}`, then nothing for 9 s; then the commands below.

| Files | What they show |
|---|---|
| 01, 02 | scout has ended while the conversation waits. Before: nothing. After: the line at once, and a turn in which the agent reads it |
| 03 | the same with settings `notifySpawner: "queue"`: the line says that the agent hears of it with the next message |
| 04, 05, 06 | `onlybash attach box:scout`, 0.35 s after Enter. Before: an empty window (04 is empty). After: "Connecting to box…" |
| 07, 08 | the overview after a second, short turn of scout. Before: 44s, the age of the session. After: 0s, that turn |
| 09, 10 | `session list`, and `attach` and `rm` with a name that two sessions match. After: names, and ids as `box:<id>` |
| 11, 12 | on box: a background session whose turn failed. Before: `running`. After: `stopped` |

Attach until the conversation is drawn, five times each, same stand-in:

| | before | after |
|---|---|---|
| time | 4.5, 3.8, 3.8, 3.7, 3.8 s | 1.4, 1.3, 1.1, 1.0, 1.0 s |
| new connections through the tunnel, first attach | 17 | 6 |
| ssh commands to set up a host, before the tunnel | 3 | 1 |

Connections through the tunnel, opened / still open:

| | before | after |
|---|---|---|
| attached and idle for 40 s | 26 / 25 | 11 / 4 |
| then 20 times `onlybash logs box:scout` | 87 / 85 | 11 / 3 |

Before, an unused connection was closed after 90 s: of 38 opened, 35 were open
after 60 s and 2 after 95 s.

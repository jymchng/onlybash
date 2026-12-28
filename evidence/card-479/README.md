# Card 479: what happens when the machine lets OnlyBash down

Each case was done to the built program with a stand-in model on a throwaway home. "Fixed" names the pull request; "fine" was
fine before. Captures: README-killed.md (738), README-damaged.md (757), README-clock.md (772), README-one-daemon.md.

| Case | What a person sees | What is lost | |
| --- | --- | --- | --- |
| **Daemon killed** (KILL): idle | the next prompt works | nothing | fine |
| before the request | "The OnlyBash daemon ended without warning…", the prompt stays | nothing; it is not sent twice | fine |
| in the answer | the same; the part that was shown | was: that part, once the conversation was opened again | fixed, 738 |
| in a command | the same; opened again: "may not have finished: COMMAND" | the command's result; it ran once. Was: also that it had run | fixed, 738 |
| just after the answer, while the file is written | was: the finished turn listed as failed | nothing | fixed, 738 |
| 12 times at random, a command each | as above | no command ran twice, no temporary files stay | fine |
| two clients attached | both find the same new daemon and go on | nothing | fine |
| `onlybash -p` | the reason, exit status 1 | was: the part of the answer that came | fixed, 738 |
| **Disk full** (tmpfs, 5 MB) | "cannot be saved: the disk is full. It goes on in memory" | nothing, once there is room | fine |
| `stop` or `restart` then | was: "✓ daemon stopped". Now it refuses and says why; `--force` | was: every turn since | fixed, 757 |
| **Home read-only** | at the start: which file; while it runs: as with a full disk | nothing, once it is writable | fine; git's words fixed, 757 |
| **File cut or empty**: conversation | was: "transcript is not valid JSON". Now it opens, with a line about it | results of commands after the cut | fixed, 757 |
| list of snapshots | was: `/rewind` stopped without a word | the files of the turns after the cut | fixed, 757 |
| `auth.json`, `installed.json`, `mcp-auth.json` | was: "unexpected end of JSON input". Now also what to do | what was in it | fixed, 757 |
| `settings.json` | the file and the line | nothing | fine |
| `daemon/state.json` | the daemon does not start; `onlybash daemon new-state` | with that command: the list of conversations | clear, not mended |
| events, turn context, spending, history, skill uses, stderr, last ending | works | that file's own content | fine |
| `daemon.lock` | works | was: a second daemon, see below | fixed, this one |
| **Files of another owner** | was: "permission denied". Now the owner and the `chown` | nothing | fixed, 757 |
| Working folder of another owner | the command says "Permission denied" | nothing | fine |
| **Clock** an hour forward, back | was: "Pondered for 1h 0m" after 12 s. Now 12 s. Order of prompts right, also after a restart | nothing | fixed, 772 |
| a schedule with a time limit then | was: "budget exceeded: runtime 1h0m12s/1m0s" after 12 s | was: that run | fixed, 772 |
| **Processor** 20 %, two busy loops | ready in 4.4 s | nothing | fine |
| **`ulimit -n 64`**, four clients | works, 20 in use | nothing | fine |
| **Memory** 200 MB, a command wants 400 | the command: 137, Killed. The daemon lives | nothing | fine |
| `ulimit -v 400000` | no Go program starts | nothing | not OnlyBash's |
| **Network** gone in the answer for 12 s | "Connection failed · retrying…", then the whole answer | nothing; asked again once | fine |
| DNS hangs | the attempts, then after 223 s "The address of … cannot be found (i/o timeout)" | nothing | fine |
| HTML instead of the API, from the server or a proxy | "answers, but not as an openai API … sign-in page" | nothing | fine |
| HTML with 502 | "Provider error 502 · retrying", ten attempts | nothing | fine |
| proxy refuses | names the proxy, the host and `NO_PROXY` | nothing | fine |
| certificate unknown, or of another host | names the host and the way out | nothing | fine |
| **Two daemons**: five clients at once, none runs | one daemon, five answers | nothing | fine |
| the daemon does not answer for 1.5 s | was: nothing. Now "slow to answer; waiting for it" | was: a second daemon; the first then overwrote its list, and a conversation was gone from it | fixed, this one |
| it never answers | the process and what to do, after 20 s | nothing | fixed, this one |
| the next one starts while the last still saves | nothing | was possible: the last seconds | fixed, this one |
| **v0.8.180** client, today's daemon | works; an idle daemon is replaced by the client's own build | nothing | fine |
| today's client, daemon of v0.8.180 | the same, the other way round | nothing | fine |

Not covered: a client of v0.8.180 still starts a second daemon when today's does not answer in time. That daemon
does not know the lock.

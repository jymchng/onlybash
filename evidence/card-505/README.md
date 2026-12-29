# Long work on bad days (card #505)

Linux/amd64, 29 December 2026. The real program in throwaway homes, a stand-in model (`scripts/st.py`) that can be down, limited, refuse the
key or answer nonsense. "Before" is `round-0.8.207` with the five branches of card #501; after is the six branches of this card on top.
No real model was asked, no real disk filled, no clock of the computer changed (tests have a clock of their own).

| Work | Disturbed by | Before | Now | Seen in |
| --- | --- | --- | --- | --- |
| goal-max | provider down, 500, 529, nonsense | five attempts gone in 7 to 15 s, a misleading question, failed after 15 min | waits, counts nothing, goes on by itself; also after a restart | `goal-max-*.txt` |
| | 429 | paused for ever | goes on at the end of the limit | test |
| | key refused, no credit | as for "down" | paused, with the provider's words | `goal-max-*.txt` |
| | daemon killed (-9) in a goal's command | goes on after 45 s at most, the phase is done again and counted, as documented | the same | walk |
| | daemon stopped while the give-up question waits | one more paid attempt over the limit, then the question | the question again | test |
| | folder moved in the middle | the phase that ran ended | the same | walk |
| /goal | provider down | paused without a word | tries again after 30 s, 2 and 5 min | `goal-*.txt` |
| | its terminal killed | "active" for ever, driven by nobody | the next terminal takes it over | `goal-*.txt` |
| workflow script | daemon killed | vanished; neither person nor model was told | both are, with how to go on | `workflow-killed.txt` |
| | provider down for one of its agents | "finished · 4 agents" | "4 agents, 1 failed", and what to do | `workflow-outage.txt` |
| background command | daemon killed | went on, with nobody who could stop it; the model was told that it had ended | ends with the daemon (not on Windows); the terminal says so | `background-killed.txt` |
| background agent | daemon killed | told to both, `send_message` goes on with it | the same | `background-killed.txt` |
| schedule | provider down for three runs | paused for good | goes on | test |
| | another time zone, clock set back | old zone until a restart; waited for the wrong date | follows within half a minute (not on Windows) | test |
| | computer asleep, daemon killed between claim and start, two daemons, folder gone, summer time | one late run; never twice; paused with the reason | the same | existing tests, code read |
| all of it | "what does it do now?" | no one place | `onlybash status` | `goal-*.txt`, `goal-max-*.txt` |

The number in a name is the width of the terminal. In `goal-max-*.txt` "tasks 0" is the script's mistake (another field), not a count.

Not tried: Windows and macOS by hand, a second computer, PostgreSQL, a disk that is really full, a real night of sleep.

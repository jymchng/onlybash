# Conversations on another computer, on bad days (card #498)

The host is a container (alpine, sshd, 700 MB, one processor) reached over SSH
with a throwaway key; the model is a stand-in that writes down every request.
`bench.sh` starts and removes it all, `s*.sh` hold the steps, `slow.py` is a line
with 2 s of delay each way on which a fifth of the pieces comes 1 to 3 s later
still, `other.py` answers in place of OnlyBash. "Before" is v0.8.204 and the
state of dev on 28 December; "now" has the three pull requests of this card.

| Case | Before | Now |
|---|---|---|
| `remote add --ssh`, `test`, `list`, start, read, answer, message both ways, `msg --wait`, stop, `/rename`, `/rewind`, `rm`, `rm --on-host` | work | the same |
| A session renamed on the host, `logs gpu:demo` with the name that `session list` shows | "no session matching" | found |
| `!` and `/memory` in an attached conversation | this computer's | refused, with the reason (`../card-498-attach`) |
| Hooks, permission mode, `/rewind` | the host's | the host's; the terminal offers no approval of its hooks |
| Network away for 5 s in a turn | the answer arrives | the same |
| Prompt sent while the network is away for 35 to 50 s | error after 30 s, "Try again"; the prompt ran once, its answer was never shown; again meant twice | `01`: sent again under one key, runs once, the answer is shown |
| The same, given up with esc | nothing said | `02`: may have arrived, and where to look |
| Network away for 60 s and for 5 min in a turn | not tried with the old program; by the code it gives up after 3 attempts in about 2 s once the connection is seen to be gone | `03`: waits, says since when; the answer appears after 15 s |
| Host's daemon stopped during the 5 min | not tried | started again by the next request |
| Answer to a permission question without a network | "Your answer did not arrive. Try again", without a question to answer; it did arrive | `05`: sent again, counts once; not after esc |
| Answer to a start or message of the agent lost on the way | error, while the session or turn runs on the host; the agent starts it again | asked again with the same key for 90 s: one session, one turn |
| sshd killed in a turn, and right after a prompt | the answer arrives | the prompt arrives, the question is shown |
| Host's daemon killed in a turn (kill -9) | "ended without warning … not started again by itself"; the next prompt works | the same |
| 2 s of delay and loss, over SSH | never connects: the tunnel had 15 s, a start failed after 55 s | connects; a start took 60 s, `msg --wait` 30 s |
| This computer asleep for 60 s in a turn (all programs of it stopped) | not tried | usable at once afterwards |
| Disk of the host full | says so, goes on in memory, saves later | the same |
| Two terminals on one conversation | both say so; only the one that asked shows the question | the same |
| Host key changed | refused; a page of ssh, cut off before the part that helps | refused; one sentence with the new fingerprint and the way to accept it |
| Wrong token, no server, no answer | "refused the token", "connection refused", "timed out" after 10 s | the same |
| Something else answers | `invalid character '<' …`, or its page | "something else than OnlyBash answers at this address" |
| IPv6 only (`http://[::1]:…`, `remote login`, `test`) | works | the same |
| Host on v0.8.203, v0.8.204, v0.8.205, this terminal new | | start, messages, attach, prompt over an outage: run once |
| This terminal on v0.8.203, v0.8.204, host new | | work; the outage shows the old fault |
| A redirect from the host | followed to this computer with its token | refused |

The terminal itself was never blocked: esc worked during the waits, and by the code none of
them is on the goroutine that draws. A prompt without a network shows its row after 30 s.

Not tried: `remote add --install` (it fetches the installer from the internet),
pictures and files (a pasted picture is refused by the code), an outage of a real
2 h (the waiting has no limit in time; a test makes 40 attempts), replacing the
host's program by a newer one while a turn runs, a TLS host.

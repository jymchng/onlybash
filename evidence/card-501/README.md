# Updating and going back while conversations are at work (card #501)

Linux/amd64, 29 December 2026. Released programs from GitHub with their checksums checked, throwaway homes, one at a time, a
stand-in model (`scripts/st.py`) and a stand-in for GitHub's release page behind a proxy with a certificate of its own
(`scripts/page.py`). 0.8.901 and 0.8.902 are this branch, built once and numbered twice. No real model was asked.
`v0.8.204` was the newest release. `.txt` is the plain screen, `.ansi` the same with colours.

## From old to new and back (`matrix.txt`, `modes.txt`)

`onlybash update` with a download, `install.sh` back to the old version, `onlybash update` again; one conversation goes through all four.

| From, and back to | Conversation goes on | Daemon switched | Permission modes and rules |
| --- | --- | --- | --- |
| 0.8.203, 0.8.202, 0.8.201 | yes, all four prompts | at once each time | the same (tried with 0.8.203 and 0.8.201) |
| 0.8.165 | yes | at once | the same |
| 0.8.142 | yes | at once | modes and rules kept; that version itself lets an allowed command redirect into a file |
| 0.8.128 (20 December) | yes | going back only with `onlybash restart`, as that version says | not tried |

`modes.txt`: conversations in plan, manual, dontAsk and acceptEdits mode, each asked for a denied command, one with an `ask` rule, an
allowed one and another. "ran" lists what ran. A settings key that the older version does not know: it does not start and names the key.

## Something goes wrong (`faults.txt`, 0.8.203 to 0.8.204)

| | Program afterwards | Conversation |
| --- | --- | --- |
| cut off, wrong checksum, GitHub's limit, sign-in page, no network, ctrl+c while nothing comes | old | goes on |
| folder not writable | old, said before loading | goes on |
| program itself read-only | new | goes on |
| two at once | new, both say so | goes on |
| a link to the program | new, the link stays; `install.sh` put a file in the link's place (fixed) | goes on |
| killed after 0.3 to 3 s, nine times | old, nothing left in the folder | goes on |
| Windows, second update with a program from before the first open | **failed: access refused** (CI of the first commit of #822; fixed) | |

## Everything at work (`at-work.txt`, `at-work/`)

A waiting question, a turn of 45 s, a background command of 70 s, a workflow of two agents, a background session, `onlybash web`, and a
schedule due in the next minute; then `onlybash update` in another terminal, and a new terminal with a prompt.

| | During | After the last one ended |
| --- | --- | --- |
| turn, command, workflow, background session | go on to their end, each once | |
| question | waits, two and a half minutes here | answered, the command ran once |
| schedule | ran on time | |
| new terminal, new prompt | answered at once | |
| each screen | | "the daemon is switching to the installed version…", "daemon switched …"; the next prompt is answered |

## A question that waits (`question.txt`)

| | 0.8.204 (`question-before/`) | this branch (`question-after/`) |
| --- | --- | --- |
| prompt in another terminal after the update | half a minute "Crunching…", then **"The OnlyBash daemon failed: the daemon is switching to a newer build; retry shortly"**: the prompt is lost | answered at once |
| the browser | not tried | answered at once, and after the switch |
| how long | until the question is answered, at most 30 minutes | |

## In CI

`test/handover`: the newest release hands over to the build, with a waiting question and a running shell, and back, on Linux and Windows.

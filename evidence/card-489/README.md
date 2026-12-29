# Card #489: from any version to any other, and back

Linux, 28 December 2026. Released programs from GitHub, a stand-in model, a throwaway home for each version. No real model was asked.
"Today" is v0.8.201; what was changed for this card was run as well where it says so.

## Data of old versions, opened by v0.8.201 (`homes/`)

Each home got, as far as the version had it: a conversation that changes files, a picture, a mentioned picture, a subagent, a
defined agent, a summary, a list of tasks, a background session, two schedules, rules (yours, the project's, a refusal), trust,
an approved hook, a plugin with a hook, two MCP servers with a sign-in.

| Made by | Conversations go on | Rules | Trust, hooks, plugin | MCP sign-in | Schedules | /rewind of files |
| --- | --- | --- | --- | --- | --- | --- |
| 0.8.60 | **not listed**: that version kept the list only while its daemon ran, so its own restart loses it too; the transcripts stay on disk | as they were | had none; asks once, with the reason | had none | had none | had none |
| 0.8.100, 0.8.140 | all, with the summary | as they were | had none; asks once, with the reason; no hook runs before | kept | had none | says that the turn is from before snapshots |
| 0.8.170, 0.8.190, 0.8.199, 0.8.200 | all, with picture and summary | as they were | kept, nothing asks again | kept | kept | restores (tried with 0.8.170, 0.8.190, 0.8.200) |

In the 0.8.60 file the answers are cut to the reminder behind them; the rules show in its last line: `t1` made, `a.txt` still there, no `made` and no `c.txt`.
No key of the settings of any of these versions is gone today (compared in the source).

**Fault:** after the computer got another name its schedules were neither listed nor run, without a word. Fixed.

## The way back

| | |
| --- | --- |
| home of 0.8.202 in 0.8.201, 0.8.200 and 0.8.199; home of 0.8.201 in 0.8.200 and 0.8.199 | the same answers but for the version. Once, on a loaded computer, 0.8.201 said that git had failed and left the project's own rules out for that command; the next commands used them |
| `/rewind` of files of 0.8.201 in 0.8.199 | restores |
| home of 0.8.201 in 0.8.60 | refuses: `json: unknown field "auth"`, nothing changed |

`journal-761/` is a test of the branch of #761 as it was on 28 December (d1862ca1), not of a release.

## PostgreSQL (`postgres/`)

| | v0.8.201 | with the change |
| --- | --- | --- |
| databases of 0.8.60, 0.8.140, 0.8.190 opened, continued, and opened by the old version again | all there | |
| three servers start at once on them while an old server works and another start was killed | **0.8.60: two of three do not start; 0.8.190: one of three, by a deadlock** | all start, every turn of the old server completes |

## `onlybash update` and `install.sh` (`update/`)

The release page was a local stand-in behind a proxy with a certificate of its own.

| | Program afterwards | What it said in v0.8.201 | Now |
| --- | --- | --- | --- |
| normal, two at once | new | | |
| same version | old | is up to date | |
| cut off | old | `unexpected EOF` | broke off after N KiB, try again |
| wrong checksum | old | checksum mismatch; not installing | and why, and what to do |
| sign-in page | old | `invalid character '<'…` | something else answers in GitHub's place |
| GitHub's limit | old | `HTTP 403` | wait an hour, or set GITHUB_TOKEN |
| files of the release not there yet | old | has no … | try again in some minutes |
| disk full (a tmpfs) | old | says so | |
| no right to write | old | says so after loading 30 MB | before loading |
| proxy that does not answer | old | says so | |
| killed while loading | old, nothing left behind | | |
| `install.sh`, dash and Alpine (busybox) | the same | no sentence when it cannot unpack; fails as root of a container without root rights | both fixed |

A turn that runs goes on to its end during an update; then the daemon switches and the open conversation goes on (`open-conversation-*`).
From 0.8.140 the turn ends too, but the open terminal of that version shows `connection refused` at the next message, because its
updater left no daemon running; the next `onlybash` starts one, and the conversations are there (`from-v0.8.140-*`).

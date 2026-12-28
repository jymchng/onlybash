# How long a start takes (card #471)

`measure.py` says what it measures. `before.txt` is the measurement before anything was changed (load 17 to 20).
`before-after.txt` has both programs in turns (`bin-471-before` is dev, `bin-471` all of the
card's changes), built alike, as a release is: 20 runs, 5 where servers are waited for; a shared machine
with 4 processors and a load of 3 to 9.

| Median / worst, ms | Before | After |
| --- | --- | --- |
| version: end | 90 / 192 | 88 / 204 |
| print, daemon off: end | 789 / 1204 | 663 / 1084 |
| print, daemon on: end | 583 / 880 | 510 / 996 |
| terminal, daemon off: first frame | 405 / 620 | 288 / 584 |
| terminal, daemon off: first key | 501 / 800 | 388 / 696 |
| terminal, daemon on: first frame | 212 / 404 | 192 / 412 |
| terminal, daemon on: first key | 302 / 580 | 300 / 496 |
| terminal, daemon off, prompt sent at once: first answer | 480 / 992 | 474 / 605 |
| resume 2,000 entries, daemon off: first frame | 416 / 896 | 294 / 784 |
| resume 2,000 entries, daemon off: first key | 502 / 1004 | 386 / 800 |
| resume 2,000 entries, daemon on: first frame | 297 / 580 | 308 / 684 |
| resume 2,000 entries, daemon on: first key | 392 / 601 | 402 / 692 |
| 50,000 files, terminal, daemon on: first frame | 143 / 292 | 146 / 321 |
| 50,000 files, terminal, daemon on: first key | 286 / 588 | 292 / 500 |
| 50,000 files, print, daemon on: end | 607 / 1105 | 511 / 1006 |
| 10 MCP servers, terminal, daemon off: first frame | 410 / 696 | 202 / 400 |
| 10 MCP servers, terminal, daemon off: first key | 512 / 792 | 289 / 515 |
| 10 MCP servers, terminal, daemon on: first frame | 198 / 401 | 178 / 380 |
| 10 MCP servers, terminal, daemon on: first key | 244 / 489 | 291 / 584 |
| 10 MCP servers, print, daemon on: end | 312 / 32152 | 374 / 492 |
| 10 MCP servers, print, daemon off: end | 32504 / 32698 | 31416 / 31552 |
| 10 MCP servers, terminal: first answer | 31896 / 32088 | 4797 / 5092 |

What the numbers do not show: with a load like this, differences under some 50 ms are noise,
such as those of `version`, of the resumed conversation with the daemon running, and of the 50,000 files.
"10 MCP servers, print, daemon on" is mostly quick on both sides because a failed server is not tried again
for 30 seconds; the 32 seconds are the run that came after that.
`-p` waits for a hanging server on purpose: nobody is there, and the first answer may be the last.

The size of the program (31.6 MB) costs a start little: `version` takes 4 ms of processor time in
all. Only its checksum, which a daemon took before it answered, grows with it: 19 ms of
processor time, now after the start.

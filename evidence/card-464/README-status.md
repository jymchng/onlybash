# Card 464: what happens when a model fails, in /status; warnings for time and tokens

The built program in tmux. A temporary home, no key, no network. 10 and 11 with `evidence/card-459/standin.py` as the model, 12 to
16 with `limits.py` (here), `ONLYBASH_MAX_RETRIES=2` and `"fallbackModel": ["standin-2"]`. `.txt` is the plain screen, `.ansi` the
same with colours.

| File | Shows |
| --- | --- |
| 10-status, 11-60-status | `/status` with fallback models and a budget, and without at 60 columns: the last three rows |
| 10-warning | an agent with `--max-runtime 30` after an answer that took 26 s |
| 12 | HTTP 429 with `Retry-After: 6`; the next request came 6 s later |
| 13 | HTTP 503 three times, then the fallback model |
| 14 | the prompt is too long: compacted, asked again |
| 15 | also too long after that: the turn ends |
| 16 | the requests of 12 to 15 as the stand-in noted them |

# Card 464: how long a silent provider is asked again

The built program in tmux, with `evidence/card-459/standin.py` as the model. A temporary home, no key, no network.
`API_TIMEOUT_MS` is 25 to 30 seconds here instead of 5 minutes. 01 is the commit before (8f1c2535), the rest this
branch. `.txt` is the plain screen, `.ansi` the same with colours.

| File | Model | Shows |
| --- | --- | --- |
| 01 | sends nothing | before: the third of ten tries |
| 02 | sends nothing | the first wait, the second and last one, the end; 2 requests |
| 03 | sends headers only, 60 columns | the same; 2 requests |
| 04 | sends nothing, `"fallbackModel": ["standin-2"]` | the first wait, then the other model; 1 request and 2 |
| 05 | sends nothing, `-p` with `stream-json` | `api_retry` with `no_response`, the end; 2 requests |

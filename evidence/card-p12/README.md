# Card P12: web search

The real program in tmux at 100 and 60 columns, as plain text (`.txt`) and
with colours (`.ansi`). The model is a stand-in for Anthropic's API that calls
`web_search` for "search: …" and says what the tool returned.

| Screen | What it shows |
|---|---|
| `01-*` | no setting: the real Bing answered with unrelated pages, so the model is told "No good result" |
| `02-*` | `"webSearch": "provider"`: the stand-in's search gives two results; it reports two searches, which cost $0.02 |

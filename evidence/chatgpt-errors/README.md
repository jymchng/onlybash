# A ChatGPT session that died

Captures of the real binary in tmux, 100 and 60 columns, before (1da2de03) and
after the repair. The stored token had ended, and a stand-in for the token
server refused the renewal as auth.openai.com does: HTTP 401 with
`{"error": {"code": "token_expired", …}}`.

- `01-print-*`: `onlybash -p hello`
- `02-conversation-*`: `hello` in the conversation

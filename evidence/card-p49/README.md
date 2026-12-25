# An MCP server that wants a sign-in during a call

The built program in tmux at 100 and 60 columns, with a stand-in model and a
stand-in server `linear` that ends its token between two calls.

| File | What it shows |
| --- | --- |
| `01-signed-in` | a call with a good token |
| `02-asked-to-sign-in` | the server refused the call: the question names it and its address, no browser is open |
| `03-waiting-for-the-browser` | after the yes |
| `04-the-call-went-out-again` | the same call, sent once more |
| `05-not-asked-twice` | the token ends again within the hour: the error, no question |
| `06-not-now` | the answer "Not now": the error |

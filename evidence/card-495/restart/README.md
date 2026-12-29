# `/restart` and `/notifications`

The built program in tmux at 100 and 60 columns, with a made-up home and a stand-in for the model.

| File | What it shows |
| --- | --- |
| `restart-same-*.txt` | `/restart` with the same program: the conversation is there, everything is read anew |
| `offer-*.txt` | another file was moved to the program's place; after the next turn the line above the prompt says so |
| `notifications-*.txt` | `/notifications`: the changed program, a failed MCP server, then what was said in passing |
| `restart-new-*.txt`, `after-*.txt` | `/restart` goes on in the new program, in the same terminal and conversation |
| `trust-again-100.txt` | a folder trusted for this session only: the new program asks again, and Enter pressed twelve times during the switch did not answer |

Seen failing without the code: `TestRestartCommand`, `TestNotifications`, `TestNewProgram`, `TestBecomeProgram`.

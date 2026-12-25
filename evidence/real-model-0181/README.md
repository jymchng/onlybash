# A real model in the terminal, branch train-0181

Taken on 2026-12-25 in tmux at 100x34 with the real binary and the model gpt-6-luna behind a
gateway that speaks Anthropic's Messages API. Home folder and project are temporary.
`NN-name.txt` is the screen as text, `.ansi` the same with colours.

| Files | Show |
| --- | --- |
| 01, 02 | a question; a file changed and its test run |
| 03 | auto mode: a harmless command runs, sending a made-up credentials file is stopped |
| 04, 05 | a subagent |
| 06 to 10 | `ultracode`: the word, the question, the run. Auto mode's judge wrongly stopped the harmless `sleep 25; echo blue` |
| 11, 12 | a picture too large to be made smaller; one that was made smaller, which this gateway then refused |
| 14 to 16 | `/compact`; the conversation after a restart of the daemon |
| 17 to 19 | a long MCP call goes to the background, and its result |
| 20 to 25 | `/deep-research`: started, paused, resumed, stopped during the search |
| 26 | `onlybash usage` |

With a stand-in that refuses pictures in this gateway's words:
`before-picture` (every later message fails too), `after-picture` and `after60-picture` (60 columns).

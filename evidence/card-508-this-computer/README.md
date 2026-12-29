# What belongs on the other computer (card #508)

`onlybash attach gpu:demo`: the conversation runs on `gpu`, a throwaway container
reached over SSH, with a stand-in model and a stand-in MCP server that wants a
sign-in. The test bench is that of `evidence/card-498-attach`. Each picture as
`.txt` and `.ansi`, 100 and 60 columns wide.

| File | What it shows |
|---|---|
| `01-mcp-sign-in` | `/mcp`, the server, Sign in. No browser opens here; the panel names the command to run on `gpu`. Before, the sign-in ran in the browser of this computer and left the token here, where the calls of this conversation never look |
| `02-dropped-file` | a file dropped on the terminal and sent with a prompt. The path belongs to this computer (`/home/me/plan.pdf` stands for the folder of the test); before, nothing said that the agent looks for it on `gpu` |

The question that a call asks when its sign-in has run out, and a pasted picture, are
checked in `TestSignInForACallOnAHost` and `TestPicturesAndFilesForAHost`.

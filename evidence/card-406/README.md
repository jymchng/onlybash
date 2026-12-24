# Card 406: resources and prompts of an MCP server

The built program in tmux with a stand-in model and a small MCP server, `docs`, that has
two resources, a page for applications (not listed) and two prompts. One resource has
escape sequences in its name. Manual mode. 100 and 60 columns; `.ansi` has the colours.

| Files | What they show |
| --- | --- |
| `01-*` | the server's prompts in the `/` menu |
| `02-*` | a prompt with two arguments was run |
| `03-*` | an argument is missing |
| `04-*` | a resource found by its name in the `@` picker |
| `05-*` | its text went with the prompt |
| `06-*` | the agent asks before it reads one itself |
| `07-print.txt` | with `-p` |

The stand-in repeats the end of what it was sent, so parts of the added text show in its
answers.

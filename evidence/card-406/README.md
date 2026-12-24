# Card 406: resources, prompts and questions of an MCP server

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
| `11-*` | another server, `git`, asks something while its tool runs |
| `12-*`, `13-*` | the second field; everything before it is sent |
| `14-*` | a number was wanted: asked again |
| `15-*` | the server has the answers |
| `16-*` | declined with esc; the turn goes on |
| `17-print.txt` | a question with `-p`: declined, and the agent knows |
| `21-*` | `/mcp` and its words |
| `22-*` | `disable git`; `enable all`, which leaves the project's server for a look; a name that is not there |
| `23-*` | a server's page with Reconnect and Disable |
| `24-*` | a project's server with a `headersHelper`: the command is shown before it is approved |

The stand-in repeats the end of what it was sent, so parts of the added text show in its
answers.

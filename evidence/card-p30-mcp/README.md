# MCP: links, several choices, folders, changed tools

The built program in tmux at 100 and 60 columns, with a stand-in model that
calls the tool it is told to, a stand-in MCP server over HTTP, and a stand-in
for `xdg-open` that writes down what it is asked to open. The project was
started with `--add-dir libs`.

- 01: a server asks to open a link: the whole address, its host, the server's
  name. Nothing has been opened.
- 02: after `Open the link`: the browser was started with that address, and the
  server learned only `accept`.
- 03: another tool refuses its call until the link is opened (error -32042).
  OnlyBash waits for the server.
- 04: the server says that it is finished: the question closes and the call is
  sent again, with nothing pressed.
- 05 to 08: a form with two fields of several choices. `binaries` is marked at
  the start because it is the server's default. The server gets two lists.
- 09: the server asks for the folders: the project's and the added one.
- 10: a tool that the server added between two calls is there for the next
  request.

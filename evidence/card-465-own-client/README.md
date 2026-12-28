# Card #465: an MCP sign-in with a client of your own

This change in a throwaway home, at 100 and 60 columns (`walk.sh`). `auth.py` is an MCP server behind a sign-in that knows one client: the id `me`,
a secret, and the redirect address `http://localhost:8123/callback`. It refuses every other one. `curl` stands in for the browser. The secret in these files is made up.

* 01: `mcp add … --client-secret` asks for the secret; it is typed here, and not shown.
* 02: `mcp get` says only that there is one.
* 03: another program has port 8123: the error names it.
* 04, 05: signed in, and `/mcp` shows the server connected.
* 06: signing out deletes the secret too, and says so. After that no file of the home or the project had it, nor any capture (the `0` and the empty list at the end of the walk).

Without the change `mcp add` does not know the flags, so there is no walk to compare.

# The browser UI, page and server together

`together.sh` starts the built program in tmux with a stand-in for the model (`model.py`, `attack.md`, and `door.py`, an MCP
server that asks), and `onlybash web`. `together.mjs` then uses the page in Chromium with Playwright, types in the terminal
and looks at it: `walk-phone.txt` at 390 pixels, `walk-desk-proxy.txt` at 1280 behind nginx with TLS, set up as in
docs/web.md. All names but the test's own resolve to nothing, and a request to another address fails the walk.

| Pictures (`phone-…`, `desk-proxy-…`) | |
| --- | --- |
| list, used-address, live, permission, second-tap, question, mcp-question, mcp-second-tap, stopped | the ordinary way |
| other-page | the page that was not first with its answer |
| attack, attack-permission, attack-list, long-line | hostile text as text, one line of a megabyte |
| bypass | the terminal went to bypassPermissions: the page keeps the message |
| made-up-device | a hook says yes to every call, and a command that would sign a browser in still asks |
| after-restart, no-connection, revoked | the daemon restarted; `onlybash web` killed; the device signed out |

Playwright and Chromium come from this computer; nothing of them is in the repository or in CI.

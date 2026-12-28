# Card #465: an MCP server that hangs is given up

This change on part 1 of the card, in a throwaway home with a stand-in model (`walk.sh`), at 100 and 60 columns. `slow.py` is a server on stdio:
`steps` reports progress each half second for 4 s, `hang` never answers. The limit without a sign of life is set to 3 s, a call goes to the background after 1.5 s.

* 01: `call steps` takes longer than the limit, and its progress keeps it: completed.
* 02: `call hang` failed in the background.
* 03: `onlybash -p "call hang"`: the agent hears the server and the time, after 4 s in all. Without the change this waits until somebody stops it; that was not recorded.
* 04 (only at 100): `onlybash mcp list` with a server whose list of tools never comes, failed after 60 s with this reason, and an entry whose `"timeout"` is 500.

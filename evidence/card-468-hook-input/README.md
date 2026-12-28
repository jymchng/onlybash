# What the input of a hook says

`walk.sh` with a stand-in model and a small MCP server (no key, no network), manual mode. One hook on `PermissionRequest`, `PostToolUse`,
`PostToolUseFailure` and `Stop` keeps what it reads. `after-100`, `after-60`: the MCP call at its prompt (01), and the end of the last turn, while
`sleep 40` still runs (02). `03-heard.txt` has the new fields of each event, among them the failed `ls` as `PostToolUseFailure`.

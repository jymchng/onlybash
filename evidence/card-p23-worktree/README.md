# A pull request in a worktree

`onlybash -w '#7'` with the built program in tmux at 100 and 60 columns. The
pull request brings settings with a hook and an allow rule, and an MCP server.

- 01: the main checkout is asked about, before anything is fetched into it.
- 02: the worktree is asked about by itself.
- 03: its hook and its MCP server wait for an approval.
- 04: the commit is the pull request's.
- 05: a number that `origin` does not have.

# Claude Code's GitHub Action, compared with ours (24 December 2026)

Sources: <https://code.claude.com/docs/en/github-actions> and `docs/security.md`
of <https://github.com/anthropics/claude-code-action>. Nothing was run.

| Subject | Claude Code | `action.yml` here |
| --- | --- | --- |
| Pull requests from forks | skipped unless `allow_fork_prs` | skipped, no switch |
| Who may start it | people with write access; `allowed_non_write_users` | owner, member or collaborator by `author_association`, no switch |
| Tools | the built-in ones, more with `--allowedTools` | none |
| Checkout | in most examples | none |
| Result in the job summary | off (`display_report`), "if you trust everyone who writes the commits and issues" | on: issue #52 asks for it, and with no tools the answer holds only what the workflow passed in |
| Log of the run | off (`show_full_output`) | the answer is not printed |
| Limit | `--max-turns`, no default | $1 and three turns |

`author_association` is weaker than a check of write access: a collaborator or
member with read access passes. Asking for the permission needs one more call
with GitHub's token.

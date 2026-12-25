# Logins hidden from sandboxed commands

From Claude Code's public documentation (`sandbox-reference`, `settings-reference`,
`sandbox-troubleshooting`), read on 25 December 2026. The installed program was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| hides SSH, AWS, Google Cloud, Azure, Okta, Vault, Terraform, GnuPG and its own sign-in files from sandboxed commands (2.1.341); of `~/.ssh` it leaves `known_hosts`, `allowed_signers` and up to 100 `*.pub` files | the same list |
| "The list applies only to sandboxed commands. Claude's Read tool … can still read these locations" | the file tools of the agent follow the sandbox, so they do not either |
| "add its exact path to `filesystem.allowRead`"; `credentials.preset: "none"` turns the list off; neither opens a login from a repository's settings | the same; nothing in a project's `sandbox` is used |
| "A location is also readable if you start Claude Code inside it or grant write access to it" | the same; of a login the work folder is only a part of, only that part |
| `preset: "none"` counts from managed settings only when `filesystem.allowManagedReadPathsOnly` is on | that key is not there; a managed `preset: "standard"` is final, and with a managed `denyRead` only the managed `allowRead` counts |
| "SSH agent: use a key file, because the SSH agent's socket is blocked by default" | the same: with the network on every socket outside the workspace is hidden |

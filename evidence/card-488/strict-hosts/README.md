# Only listed hosts: `strictAllowlist`, `allowManagedDomainsOnly` (card #488, P140)

The built program in tmux at 100 and 60 columns, sandbox `workspace-write`, a stand-in for the model that runs one command.
The command asks the sandbox's proxy for `packages.example`; no such host is contacted.

| File | Shows |
| --- | --- |
| `01-without-the-key-the-host-is-offered` | as before: the note offers `ctrl+x o` and `ctrl+x y` |
| `02-with-the-managed-key-nothing-is-offered` | `allowManagedDomainsOnly` in the managed settings: refused in bypass mode too, the model is told that no other host can be allowed, the note offers nothing |
| `03-permissions-says-why` | `/permissions`, Recently blocked |
| `04-sandbox-says-why` | `/sandbox` names the key and its file |
| `05-a-repositorys-key-is-named` | `strictAllowlist` in a repository's settings does nothing and is named |

That an approval given earlier in the conversation no longer counts, and Landlock, are in `internal/server/sandbox_closed_test.go`.

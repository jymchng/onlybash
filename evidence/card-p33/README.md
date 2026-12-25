# Card P33, first part: the sandbox hides logins

The built program in tmux, with a stand-in model that runs the command it is given, a
throwaway home folder and made-up files `~/.ssh/id_test`, `~/.ssh/id_test.pub` and
`~/.aws/credentials`. Typed each time: `run: head ~/.ssh/* ~/.aws/*`.

| File | Settings | Shows |
| --- | --- | --- |
| `01-before` | `"sandbox": {"mode": "workspace-write"}`, a build of the day without this change (`e913f747`) | the key and the login are printed |
| `02-hidden-by-default` | the same, with this change | only the public key can be read |
| `03-aws-opened` | with `"filesystem": {"allowRead": ["~/.aws"]}` | `~/.aws` too, the key still not |
| `04`, `05` | as 02 and 03 | 60 columns |

`.txt` is plain, `.ansi` has the colours (`cat` it).

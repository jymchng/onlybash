# Card P33, second part: hosts allowed one by one

The built program in tmux, with a stand-in model that runs the command it is given, a
throwaway home folder and a small web server on this computer. `"sandbox": {"mode":
"workspace-write"}`, `sandboxNetwork` not set. Typed:
`run: curl -sS --noproxy '' http://127.0.0.1:PORT/` (`--noproxy ''` because programs do
not ask a proxy for this computer's own address).

| File | Shows |
| --- | --- |
| `01-refused-and-offered` | the host is refused at once, and offered after the turn |
| `02-allowed-in-this-session` | after `ctrl+x o` |
| `03-works-now` | the same command gets the page; `example.test`, asked for with it, is refused and offered |
| `04-permissions` | `/permissions`, Recently blocked |
| `05`, `06` | 60 columns; `06` after `ctrl+x y` (always) |

`.txt` is plain, `.ansi` has the colours (`cat` it).

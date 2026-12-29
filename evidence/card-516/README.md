# Card #516: Windows, walked through

The screens come from the real program in a pseudo console on GitHub's `windows-latest`
(Windows 10.0.26100), with a stand-in model: `test/windows`, which CI runs. They are what the
terminal showed, as text. The versions 1.0.0 and 99.0.0 are the walk's own. `D:\t\Test…` is the
runner's temporary folder.

What the walk found, and what it shows now:

| what a person did | before | now |
|---|---|---|
| Ctrl+C on `sleep 97 \| cat` | both went on: "after ctrl+c: 1 of sleep.exe still run" | they end; `screens/cmd-17-…` |
| `!sleep 96 \| cat`, then esc | not tried before the repair | it ends; `screens/cmd-18-…` |
| the daemon was killed while a background command ran | "after the daemon was killed: 2 of sleep.exe still run" | none is left, and the screen says so; `screens/cmd-24-…`, `cmd-25-…` |
| any command of the agent | `TestNoWindowOpens` with the old flag: `VISIBLE`, a console window over the others | no window |
| a computer without Git | no word: commands run in `cmd.exe` | a notice with what to do, at the start (`powershell-01-…`) and in `onlybash doctor` (`powershell-06-…`) |
| a command there, in a folder of the network | it ran in `C:\Windows` (`before-powershell-02-…`) | it does not run, and the reason stands there (`powershell-02-…`, `-03-…`) |
| the same folder by its drive letter | worked | `powershell-04-…` |
| `sed -i` on a file with Windows line ends | "first line\r\n" became "first line\n" | the model is told of `sed -b -i`; the file keeps them |
| `/copy` with umlauts | `clip.exe` got UTF-8 and reads the old code page (known, not photographed) | `TestCopyKeepsUmlauts`; also what `/copy` sends in WSL |
| the computer's time zone went from UTC to Tokyo, the daemon ran on | the next 09:00 stayed that of UTC until a restart (as the documentation said; not photographed) | `screens/zone-01-…` and `zone-02-…`: today, then tomorrow, as it was 15:00 there |

What worked at once: the first start with its two questions, a home and a project with spaces
and umlauts, OnlyBash's folder on another drive, paths over 260 characters, `/diff`, `/rewind`
with files, `/resume`, `onlybash update` while the program was open in another window, and
removing it all (`cmd-32-…`).

`docs/windows.md` has a block for PowerShell that installs OnlyBash. It ran on the runner as
it stands on the page, twice (the folder is in `PATH` once), and so did the one that removes it.

Time in CI: 74 s for the day, 40 s beside it for the computer without Git; the job took 1 min
50 s, beside the others.

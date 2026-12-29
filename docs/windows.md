# On Windows

OnlyBash is one program, `onlybash.exe`, for Windows 10 and 11, on
amd64 and arm64. It runs in Windows Terminal, in the old console window, and in the terminals
of editors, from PowerShell or `cmd`. Every change is
[walked through on a real Windows](BRANCHING.md#the-walk-on-windows).

The other way is [WSL 2](https://learn.microsoft.com/windows/wsl/install): there OnlyBash is
the Linux program, with the [sandbox](configuration.md#command-sandbox). Prefer it when you
let the agent work without questions, and for projects that are built on Linux.

## Install

**1. Git for Windows.** It brings the Bash that the agent's commands run in:

```powershell
winget install Git.Git
```

**2. OnlyBash.** Paste this into PowerShell. It downloads the newest release, checks it, puts it
into a folder of yours and that folder into your `PATH`. No administrator is needed:

```powershell
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$tag  = (Invoke-RestMethod https://api.github.com/repos/jymchng/onlybash/releases/latest).tag_name
$file = "onlybash_$($tag.TrimStart('v'))_windows_$arch.zip"
$from = "https://github.com/jymchng/onlybash/releases/download/$tag"
$to   = "$env:LOCALAPPDATA\Programs\OnlyBash"
Invoke-WebRequest -UseBasicParsing "$from/$file" -OutFile "$env:TEMP\$file"
$want = ((Invoke-RestMethod "$from/checksums.txt") -split "`n" | Select-String -SimpleMatch $file).ToString().Split(' ')[0]
if ((Get-FileHash "$env:TEMP\$file").Hash -ne $want) { throw 'the download is damaged' }
Expand-Archive -Force "$env:TEMP\$file" $to
$path = [Environment]::GetEnvironmentVariable('Path', 'User')
if (";$path;" -notlike "*;$to;*") { [Environment]::SetEnvironmentVariable('Path', "$path;$to".TrimStart(';'), 'User') }
```

**3.** Open a new window, go to your project and write `onlybash`.

`onlybash update` brings the next version, also while OnlyBash is open in other windows: they
go on, and `/restart` switches them.

**To remove it**, in PowerShell. The second line also deletes your settings, keys and
conversations:

```powershell
onlybash stop; Remove-Item -Recurse "$env:LOCALAPPDATA\Programs\OnlyBash"
Remove-Item -Recurse "$env:USERPROFILE\.onlybash"
```

## Which shell runs the commands

| There is | The agent's commands, `!` commands, hooks and the status line run in |
| --- | --- |
| Git for Windows | its Bash. It is found beside `git.exe`, and in `Program Files` and `AppData\Local\Programs` |
| `ONLYBASH_SHELL` with a path | that shell |
| neither | `cmd.exe` for the agent, PowerShell for `!`. OnlyBash says so at the start and in `onlybash doctor` |

A Bash of WSL is never used: it would see your project under another path. `cmd.exe` is a
makeshift: models write for Bash, and most hooks and plugins need it. OnlyBash is also more
careful there: no command counts as read-only, and a permission rule covers nothing
behind a `&` or `|`, quoted or not. In a folder of the network (`\\server\share`)
`cmd.exe` would go to `C:\Windows` and run the command there, so OnlyBash runs none.

[PowerShell hooks](configuration.md#hooks) work. The agent has no tool for PowerShell; in Bash it can write
`powershell.exe -Command "…"`.

## What works, and what does not

| | |
| --- | --- |
| Folders with spaces and umlauts, folders of the network, paths over 260 characters | yes; Git needs `git config --global core.longpaths true` for the last |
| OnlyBash's own folder on another drive | yes: `ONLYBASH_HOME` |
| Line ends | files stay as they are, with one exception: `sed -i` of Git's Bash makes CRLF into LF. The model is told to write `sed -b -i`, which does not |
| Copying | `/copy` and a selection go to the clipboard, umlauts and emoji too. `Ctrl+V` pastes a picture, or `Alt+V` where the terminal keeps `Ctrl+V` |
| Colours | as in the terminal |
| Notifications | none by itself: set `"preferredNotifChannel": "terminal_bell"`. Windows Terminal then rings and marks the tab |
| A line break in the prompt | `Ctrl+J`, or `\` and Enter. `Shift+Enter` does not work |
| `Ctrl+C`, a closed window | the command ends with all that it started |
| A daemon that crashed or was killed | commands, hooks and MCP servers end with it |
| Schedules | yes, also after the computer's time zone changed |
| The [sandbox](configuration.md#where-the-sandbox-works) | **no.** Commands can read, write and reach all that you can. Permission rules and questions hold; `"executor": "docker"` confines commands, with Docker Desktop |
| [SSH hosts](configuration.md#remote-hosts) of `onlybash remote` | no: Windows' `ssh` has no shared connections. A host with a `url` works |
| Hooks with `args` | with the bash of Git for Windows; an argument that begins with `/` is taken for a path, as always in that shell |

When something is wrong, `onlybash doctor` names the shell, the folders and what to do.

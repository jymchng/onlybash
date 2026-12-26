# The last hook events, async output and `terminalSequence`

Read on 2026-12-26 from the public page `hooks` (card #436).

- `TeammateIdle`: input `teammate_name`, `team_name` (deprecated there, still sent). Exit 2 keeps the teammate working with the reason,
  `continue: false` stops it. No matcher.
- `DirectoryAdded`: input `directory`, `source` (`slash_command`, `register_repo_root`), which the matcher sees. In the background; blocks nothing.
- `Elicitation`, `ElicitationResult`: the matcher sees the server's name. `action` (`accept`, `decline`, `cancel`) and `content`; exit 2 declines.
- `async`: `additionalContext` and `systemMessage` come with the next request, and start no turn by themselves.
- `attachments` of `UserPromptSubmit`: `type`, `media_type`, `file_path`.
- `terminalSequence`: OSC 0, 1, 2, 9, 99, 777 and a bell, ended by BEL or ST.
- `MessageDisplay`: `turn_id`, `message_id`, `index`, `final`, `delta`; answer `displayContent`; screen only.

Stricter here, because one number can carry a command as well as a notification: OSC 9 with a number first is a command in ConEmu
(`9;7` starts a program), so only text and `9;4` pass; OSC 99 can make kitty write an answer into the prompt, so its keys are a list
without questions and reports; OSC 777 passes with `notify` only. Text may hold printable characters and U+200D only: no C0, C1 or
bidi characters, so nothing can end it early. The daemon checks, and the terminal checks again.

`MessageDisplay` is not in: it was written and tested, and with it the program was over the size this change may add.

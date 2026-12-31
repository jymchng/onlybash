# Mode locks and other managed values that cannot be read (card #531)

Managed settings of these pictures: `{"disableAutoMode":true,"permissions":{"disableBypassPermissionsMode":"disabled"}}`;
a stand-in model, a throwaway home. The managed file is a temporary one, shown as `/etc/onlybash/managed.json`.

| File | What it shows |
| --- | --- |
| `after-100`, `after-60` (`.txt`, `.ansi`) | the start in a terminal: both keys are named, and the conversation is in manual |
| `after-commands.txt` | `--dangerously-skip-permissions` is refused, and `config check` names both |
| `before-tests.txt` | the new tests on the code before: they fail |

Before, the built program started in `bypassPermissions` with the first of these managed files and in `auto` with the
second, said nothing, and `config check` called the file good:

    {"permissions":{"disableBypassPermissionsMode":"disabled"}}
    {"disableAutoMode":true}

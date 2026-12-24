# Card #393: restrictions in the settings

Branch card-393-limits, with cards 392 and 396 in it, built as v0.8.168. A stand-in model, a home folder of its own.

Files 01 to 06 have these settings: `maxEffortLevel`, `deniedMcpServers`, a `PreToolUse` hook on
`Edit|Write`, `disableAutoMode`, `availableModels: ["small-1"]` and `spinnerTipsEnabled`, a key about the look.

| File | Typed | Shows |
| --- | --- | --- |
| 01 (100 columns), 04 (60) | nothing | one warning for each restriction without effect, none for the look; the footer says manual mode |
| 02, 05 | `Hello` | the model that is not allowed is replaced, and that is said once |
| 03, 06 | `/locked`, a skill with `disallowed-tools: Bash` | bash is refused for the rest of the turn |
| 07 | in the file | the warnings with `-p`, `config check` and `doctor`; `availableModels`, `disableAutoMode`, `sandbox.enabled` and `requiredMinimumVersion` |
| 08 | in the file | `failIfUnavailable` where the system has no sandbox |

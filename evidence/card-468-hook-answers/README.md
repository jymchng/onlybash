# What the answer of a hook can change

`walk.sh` with the stand-in model (no key, no network), manual mode. `after-100`, `after-60`:

- 01: a `UserPromptSubmit` hook names the conversation (line under the prompt, name in the border); a `PermissionRequest` hook changes
  `touch a` to `touch b`, and a line says so.
- 02: `updatedPermissions`: the rule for this conversation is added; the shared settings and bypass mode are refused, each with a line.
- 03: a command that the rule does not cover is asked about as before.

# The system prompt and subagents from the command line

Read on 2026-12-24 in the public documentation: `cli-reference`, `sub-agents` ("Choose the
subagent scope"), `errors` ("Invalid `--agents` configuration") and `model-config` ("Set the
auto-compact window"). The installed program was not used. For card #401.

- A prompt flag and its file form: "the contents of `style.md`, a blank line, and then" the text;
  "the file's contents come first even if you pass" the text first.
- `--agents`: priority 2, over project and user files. A path only with `--print`. "Each top-level
  key in the JSON is an agent's name"; "Don't start a name with `-`"; "`prompt` may be empty";
  "`color` and `experimental` aren't accepted here and are ignored rather than rejected".
- An invalid value ends the start with exit code 1, one line for each problem, at most 20 and then
  "…and N more". With `--resume` an inline value is not checked.
- `--autocompact`: a token count, `500k` or `1M`, or "a bare number from 100 to 1000, meaning
  thousands"; at least 100K. It "overrides a window set in any settings scope, including managed
  settings"; the environment variable goes before it.

## What OnlyBash does otherwise, and why

- `--agents` is checked with `--resume` too: a restriction that is not read would not hold.
- `--autocompact` stays under the managed settings, as every option here that stands for a setting.
  It takes less than 100K, as `/autocompact` does: local models have small windows.
- Fields that need a server, a hook or more turns do nothing, as in agent files, and are named.

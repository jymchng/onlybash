# Card #456: an MCP tool that asks for a person at every call

Dev 315c4c74 with this change (`after-100/`, `after-60/`) and with the old question and the old internal/mcp (`before-100/`). Stand-in model and a small server
on stdio, `bank`, whose tool `pay` has `"_meta": {"anthropic/requiresUserInteraction": true}`. Settings: bypass mode, and an allow rule for `mcp__bank__pay`.

Typed: `pay acme` and `Enter` for yes (01); `pay acme` again and `Esc` (03, 04); `onlybash -p "pay acme"` (05).
Before, the tool ran each time and nobody was asked. After, it is asked about twice, without "don't ask again", and `-p` refuses it.

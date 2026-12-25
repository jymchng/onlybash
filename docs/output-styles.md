# Output styles

An output style tells the model how to answer: role, tone, format. It works as in
[Claude Code](https://code.claude.com/docs/en/output-styles), and Claude Code's
style files work unchanged.

| Style | What changes |
| --- | --- |
| `default` | Nothing: no style |
| `Proactive` | Starts at once and settles routine questions itself. It still asks before it deletes data or changes shared systems, and your permission mode stays |
| `Concise` | The result first, no preamble, no recap |
| `Explanatory` | Adds short `Insight` blocks on why the code is as it is |
| `Learning` | The same, and leaves small pieces of code (`TODO(human)`) for you to write |

## Choose one

* `/output-style` lists the styles, `/output-style concise` switches. Upper and
  lower case do not matter. It also works with `-p`: `onlybash -p "/output-style concise"`.
* `/config`, then **Output style**, shows the same list and starts the command for you.
* `onlybash config set outputStyle Concise` makes it your default everywhere.

The first two save `outputStyle` in the project's `.onlybash/settings.local.json`.
The file that counts is, from the strongest: managed settings, `--settings`, the
project's `settings.local.json`, its `settings.json`, your own `settings.json`.
`/status` shows the style in use. A name that does not exist is reported with the
list of those that do, and the default is used.

A change counts **from your next message**. The model gets the new instructions
with that message, and what was sent before stays as it was, so the provider's
prompt cache keeps working. After a compaction the style is in the system prompt.

## Write your own

A Markdown file; its name is the style's name unless `name` says otherwise:

```markdown
---
name: Diagrams first
description: Lead every explanation with a diagram
keep-coding-instructions: true
---

When you explain code or data flow, start with a Mermaid diagram.
```

| Field | Meaning |
| --- | --- |
| `name`, `description` | Shown in the lists |
| `keep-coding-instructions` | `true` keeps OnlyBash's instructions for software engineering ("Doing tasks" in [prompts.md](prompts.md)). Without it they are left out: right for a writing assistant, wrong for a programmer who only wants another tone |

Where the files go. For a name that exists twice, the first in this list counts,
and a file goes before a built-in style:

1. `.onlybash/output-styles/` or `.claude/output-styles/` beside the managed settings file
2. the same two folders in the project, from the working folder up to the top of the repository
3. `~/.onlybash/output-styles/`, then `~/.claude/output-styles/`

A file is read when a turn starts, so an edit counts from the next message; no
restart is needed. At most 64 KiB of a file are read.

## What a style cannot do

A style is only text for the model. It adds no tool, changes no permission rule or
mode, and nothing in it is run: `` !`command` `` and `@file` stay plain text. The
rules on careful actions stay in the prompt with every style.

**A project's own styles, and an `outputStyle` in its committed `settings.json`,
count only in a git repository that you trust** (`onlybash trust`; see
[Trusting a folder](configuration.md#trusting-a-folder)).

Styles apply to the main conversation. Subagents and the phases of goal-max have
instructions of their own. `--system-prompt` replaces the style with the rest of
the prompt; with `--bare` only managed settings and `--settings` choose one. A
server on another computer uses its own settings, and one that is not the per-user
daemon has no styles. Styles of a [plugin](plugins.md) that is on are in the list as `plugin:name`.

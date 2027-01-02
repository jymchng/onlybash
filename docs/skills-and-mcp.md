# Skills and MCP servers

OnlyBash supports Agent Skills and Model Context Protocol (MCP) servers the
way Claude Code does, and reads Claude Code's own files, so a project set up
for one works in the other.

Plugins bundle both: see [plugins.md](plugins.md).

Both follow one rule: they add capabilities and say what exists;
nothing in the runtime tells the model when to use them.

## Skills

A skill is a directory with a `SKILL.md` file: YAML frontmatter, then the
instructions. Anything else in the directory (scripts, references, templates)
is the skill's to use.

```markdown
---
name: release-notes
description: Write release notes from the git log.
when_to_use: Use when asked for a changelog or release notes.
argument-hint: "[version]"
arguments: version
allowed-tools: Bash(git *)
---
Summarise the commits since the last tag for version $version.
See template.md for the format.
```

| Field | |
| --- | --- |
| `name` | letters and digits of any alphabet, `-`, `_` and `.`; at most 64 characters. A plugin's own name has `A-Z a-z 0-9` only |
| `description`, `when_to_use` | what the model reads to decide, 1,536 characters together |
| `argument-hint` | shown dim after `/release-notes ` when the name is complete |
| `arguments` | names for `$version` and so on |
| `allowed-tools` | not asked about from here to the end of the turn ([more](#what-allowed-tools-allows)) |
| `disallowed-tools` | refused from here to the end of the turn |
| `model` | for the turn, when you type `/release-notes` |
| `effort` | for the rest of the turn, also when the model loads the skill |
| `paths` | the files it is for |
| `context: fork`, `agent`, `background` | runs in a [subagent of its own](#a-skill-in-a-subagent) |
| `disable-model-invocation: true` | only you can run it |
| `user-invocable: false` | only the model can load it |

`disallowed-tools` takes the names and rules of `permissions.deny`. A subagent that
the turn starts is not bound by it; use a deny rule in the settings for that.

**More about some of them.**

- `when_to_use` and `description` together count up to 1,536 characters. The model always sees
  the names of all your skills. When their descriptions together take more than 16,000
  characters, it sees only the beginning of the longest, so put the main use first; `/skills`
  and `/skill-doctor` then say how many are shortened. To make room, switch skills you do not
  need off or to `name-only` in `/skills`.
- `arguments` is a list or names between blanks. `$issue` is then the argument at
  that place, and nothing when there is none; `\$issue` stays as it is.
- Quotes keep words together: `/release-notes "2.0 beta" main` makes `$0` `2.0 beta`.
- A number behind one or two capitals, such as `US$1` or `ID$1`, stays as it is; `ID$ARGUMENTS[1]` puts the argument there.
  `$ARGUMENTS` is always the whole text as typed.
- `model` counts for the turn in which you type `/name`; the conversation keeps its
  own, and a line says which one the turn uses. It takes a model id from `/model`, a
  Claude family (`opus`, `sonnet`, `haiku`, `fable`: the newest one your provider
  offers), a name in your [`agentModels`](agents.md), `provider/model`, or `inherit`.
  Another provider only for your own skills, not for a project's or a plugin's. With
  a model that `/model` does not list, or that `availableModels` leaves out, the turn uses the
  conversation's and says so. Another model reads the whole conversation again
  without the provider's cache.
- `effort` is `low`, `medium`, `high`, `xhigh`, `max` or [a level of your own](configuration.md#a-level-of-your-own), for the rest of the turn.
  `ONLYBASH_EFFORT_LEVEL` goes before it.
- `paths` keeps the skill out of the list that the model has from the start. It hears of
  the skill with the result of the first command that names a file they match. They are
  patterns as in [rules](configuration.md#scoped-instructions), relative to the folder
  you start in. You can type `/name` at any time.
- A field that does nothing here (`shell`, `metadata`,
  `license`, a misspelt one) is named in `/skills` under the skill it belongs to.

#### A skill in a subagent

With `context: fork` a new subagent gets the skill's text as its task. It sees nothing
of the conversation, so the text has to say everything; to hand over a task *with* the
conversation, use [`/subtask`](tui.md#fork-and-subtask).

```markdown
---
name: deep-research
description: Research a topic thoroughly
context: fork
agent: explorer
---
Research $ARGUMENTS in this project. Name the files.
```

- `agent` is an [agent file](agents.md), with its tools, model and permission mode. Any
  other name makes a new subagent with your conversation's settings; without the field it is
  `general-purpose`. [`Explore` and `Plan`](agents.md#built-in) are built in.
- It works in the background and its answer comes back as a notification. With
  `background: false`, with `-p`, in a subagent, and while an earlier use of the same skill
  still works, the turn waits for the answer instead.
- `effort`, `model`, `allowed-tools` and `disallowed-tools` of the skill are the subagent's, not the
  conversation's. The permission mode, the sandbox and the deny rules are the conversation's.
- It works in the project folder, uncommitted changes included, unless the agent file
  says `isolation: worktree`.
- Rules for `Agent(…)` count, by the name in `agent`. Where a run may start no subagents,
  it reads the skill itself. So does the subagent that was started for the skill: a skill
  does not start itself again and again.
- The skill's own commands run before it starts, under the
  [usual conditions](#commands-in-a-skill).

### What `allowed-tools` allows

`allowed-tools: Bash(git add *) Bash(git commit *)` lets the agent run these commands
without asking you, from the moment you or the model uses the skill until the turn
ends. The same rules cover the [commands in the skill](#commands-in-a-skill). They are
allow rules as in `permissions.allow`, with these limits:

- A `deny` or `ask` rule of yours goes first, and what is
  [always asked about](configuration.md#dangerous-removals) stays so.
- [Auto mode's judge](configuration.md#auto-mode) still reads each command, and may block it. To let the
  scripts of your own skills run there, see
  [this answer](guides/questions-answered.md#auto-mode-blocks-the-scripts-of-my-own-skills-how-do-i-let-them-run).
- A project's skill allows nothing before you have
  [trusted](configuration.md#trusting-a-folder) the repository.
- No skill allows what approves hooks, servers or folders.
- When the closest repository is a folder that only looks like one (`HEAD` beside `refs`
  or `commondir`), no skill allows a command with `git` in it: such a folder can name
  programs that git runs.
- Where [only the administrator's rules](configuration.md#only-the-administrators-rules)
  count, only the skills that come with OnlyBash keep theirs. A skill of an MCP server has none.
- In a turn that [a program of an agent](configuration.md#programs-of-the-agent) asked for in a
  conversation that it did not begin, no skill allows anything.

**Variables.** In the text, in its [commands](#commands-in-a-skill) and in the rules of
`allowed-tools`:

| | |
| --- | --- |
| `${CLAUDE_SKILL_DIR}` | the folder of the `SKILL.md` or command file |
| `${CLAUDE_PROJECT_DIR}` | the folder the conversation works in |
| `${CLAUDE_SESSION_ID}` | the conversation's id |
| `${CLAUDE_EFFORT}` | the effort of this turn; `auto` when none is set |

With `allowed-tools: Bash(${CLAUDE_SKILL_DIR}/scripts/check.sh *)` the skill may run
`` !`${CLAUDE_SKILL_DIR}/scripts/check.sh $0` ``. Write the path in the rule as it is
in the command, quotes included. A folder with blanks in its name stays one word. A
rule whose folder has a `*` in its name does not count.

The header is read as YAML: a `#` after a blank starts a comment, outside quotes; a
value or a `[list]` may go on in indented lines; yes or no is `true`, `yes`, `on`, `1`
or `false`, `no`, `off`, `0`, in any case. A restriction that cannot be read
restricts: `disable-model-invocation: maybe` keeps the skill from the model, and a
`disallowed-tools` that is not complete allows no tool. `/skills`, `onlybash skills` and
`onlybash config check` name it. Agent files, output styles and rules are read the same way.

Every field is optional. Without `description` the first line of the text is
used; without a header the whole file is the instructions.

**Commands** are the older, one-file form, as in Claude Code. `fix.md` in a
`commands` folder is `/fix`, and `frontend/component.md` is
`/frontend:component`. The header takes the same fields, except `name`; the
rest works as for a skill, only without files of its own. The model may run a
command too, unless it says `disable-model-invocation: true`.

```markdown
---
description: Fix an issue
argument-hint: "[number]"
---
Fix issue $ARGUMENTS and add a test.
```

**Where they live** (highest precedence first; a name found twice keeps the
first):

| Directory | Scope |
| --- | --- |
| `.onlybash/skills/<name>/SKILL.md` and `.claude/skills/<name>/SKILL.md` in the folder of the [managed settings](configuration.md#settings-files), `/etc/onlybash` on Linux | [the administrator](#from-the-administrator), everybody on the machine |
| `~/.onlybash/skills/<name>/SKILL.md` | you, every project |
| `~/.claude/skills/<name>/SKILL.md` | you, shared with Claude Code |
| `<folder>/.onlybash/skills/<name>/SKILL.md` | the project (commit it) |
| `<folder>/.claude/skills/<name>/SKILL.md` | the project, shared with Claude Code |
| the same with `commands/<name>.md` | commands: a skill of the same name wins |

`<folder>` is the folder you start in and, in a git repository, every folder
above it up to the top of the repository; the nearest wins. Folders further
down come [later](#skills-of-folders-below). Starting in a repository asks once whether you trust it
([PRD-070](prds/070-folder-trust.md)), and the answer covers its skills and
commands in all these folders; there is no question about each of them, and
`-p` does not ask. If your home folder is itself a git repository, a project in
it gets only the folder you start in.

#### A skill that does not show up

`/skills`, `onlybash skills`, `onlybash config check` and `onlybash doctor` name each folder
that gives no skill, with the reason and what to do. It hides no other. The reasons:

| Said | Do |
| --- | --- |
| `a link to …, which is not there`, or `that leads back to itself` | Correct or remove the link |
| `no SKILL.md in this folder` | Write one, or remove the folder |
| `skill.md must be called SKILL.md` | Rename it. Claude Code on Linux does not load it either, and does not say so |
| `permission denied` | Give yourself the right to read the file and its folder |
| `… KiB long, and at most 1024 KiB are read` | Move details into files beside it |
| `unterminated YAML frontmatter` | Write a line `---` below the last field |
| `nothing in it` | Write the instructions |
| `invalid skill name` | Use letters, digits, `.`, `_` and `-` |
| `description is required` | The file is a link out of the project: give it a `description` |
| `not offered, as you have not trusted this repository` | [Skills of folders below](#skills-of-folders-below) wait for `onlybash trust`; `doctor` does not count this as an issue |

A skill is loaded all the same, and named, when there are no instructions below its header, when
they are longer than 256 KiB (the rest is left out), when no field of the header can be read, or
when something stands before the first `---`, so that the header counts as text.

Not named, because they are no skills by design: hidden folders, those whose name starts with `_`,
`synced` (where Claude Code keeps the skills of a claude.ai account), files that lie directly in `skills/`,
and folders that hold only folders, or skills of their own, such as a copy of a repository.

#### From the administrator

Skills, commands and agents in `.claude` or `.onlybash` beside the managed settings, such as
`/etc/onlybash/.claude/skills/deploy/SKILL.md` and `/etc/onlybash/.claude/agents/reviewer.md`, go before all others
of their name, and `/skills` and `@` mark them `managed`. Their hooks and MCP servers need no approval, and
`disableSkillShellExecution` does not count for their commands. `disableAllHooks` in the managed settings switches
their hooks off; your own does not. `--setting-sources` does not leave them out; `--bare` and `--safe-mode` do.

For that a file must be the administrator's: the file and each folder up to the one of the managed settings
belong to root, and neither their group nor others can write to them. On Windows the owner is SYSTEM, the
Administrators or TrustedInstaller. A link must stay in that folder. A file for which this is not so
does not count, and `onlybash config check` says why.

#### Skills of added folders

A folder that you name with `--add-dir` or `/add-dir` brings its skills and commands, and
its [agents](agents.md#where-files-are-read), from the next turn on. They come after your
own and the project's. The `/` menu says `(from cli)`, `/skills` shows the file.

- When the name of a skill is taken, it has the folder's name before it: with
  `--add-dir ../cli`, `/cli:verify` runs next to your project's `/verify`. When two added folders have
  one name, the folder above comes first: `/b/cli:verify`. A command whose name is taken is
  left out. `verify` in `skillOverrides` counts for both.
- Trust in your project does not cover the folder. Commands in its skills, its `hooks` and the
  MCP servers in its agent files wait for your yes there: `onlybash trust ../cli`, and
  `onlybash hooks approve` as the notice says. A folder that is not in a git repository cannot get it.
- Each turn reads the files again, so changes count during the conversation. Its settings, hooks files,
  `.mcp.json` and instruction files do not count.
- `permissions.additionalDirectories` of a settings file brings no skills: a repository could name any folder there.
- None of them with `--bare`, `--safe-mode`, or `--setting-sources` without `project`.

#### Skills of folders below

Skills in `.claude/skills` and `.onlybash/skills` of a folder below the one you start in
are not there at first. The first `bash` command that names a file in that folder, or
`view_image`, brings them: the model reads their names and descriptions with the result,
the `/` menu shows them, and they stay for the rest of the conversation. The list that the
model has from the start does not change, so the provider's cache stays valid.

- When the name is taken, the skill has its folder before it: `/apps/web:deploy` next to
  the `/deploy` of the project. `deploy` in `skillOverrides` and `Skill(deploy)` in a deny
  rule count for both.
- Only in a repository that you trust, and not in folders that git ignores, in other
  repositories, `node_modules`, `vendor`, `third_party` or dot folders.
- Not while the [sandbox](configuration.md#command-sandbox) is on, as in Claude Code: start in the
  folder itself then.
- One result names at most 8,000 bytes of skills and says how many had no room.
- `commands` folders below are not read, as in Claude Code. The `hooks` of such a skill run from your next
  message on.
- Files that a script opens by itself are not seen.

**Names of built-in commands.** As in Claude Code, a skill or command of yours
replaces the built-in one of the same name in the TUI: with
`.claude/commands/usage.md`, `/usage` runs yours. Set it to `off` in `/skills`
to get the built-in one back. When the command is the project's, the menu says
"Replaces the built-in one", and the first use in a session says so too.

**Differences from Claude Code:**

- A name that is only another name of a built-in command, such as `/undo` for
  `/rewind`, runs yours too. In Claude Code it still runs the built-in one.
- With the same skill in two folders of a repository, only the nearest is
  offered. Claude Code also offers the others, as `/apps/web:deploy`.
- A worktree does not fall back to the main checkout's skills.
- Text in an argument that looks like a variable stays text.
- A header that does not end is an error. Claude Code loads the text without
  the fields, so a `disable-model-invocation` in it would be lost.
- New and changed files are found by the next prompt, but the menu shows them
  only after `/reload-skills`.

**How the model uses them.** The `skill` tool's description lists every
skill's name and description, which is all that costs context. When the model
judges a skill relevant it calls `skill {"name": "release-notes"}` and receives
the instructions (with `$ARGUMENTS`, `$0`, `$1` … filled from `args`; one without an argument stays as it is), the
skill's directory and the list of files beside `SKILL.md`; `skill {"name": …,
"file": "template.md"}` reads one of them. Paths cannot leave the skill's
directory. When the skill's folder is a link, its files are listed too, except for a project's link to a
folder outside the project.

**How long they count.** The instructions stay in the conversation. When it is
[summarised](configuration.md#context-output-cap-prompt-caching-compaction), also with `/compact`, each skill
that was used keeps its first 5,000 tokens, and all together 25,000, the newest first. So write what matters most at the
top of `SKILL.md`. A skill that is cut or left out is named, and the model loads it again when it needs the rest;
you can also type `/<name>` again. This holds for a skill you typed, also in plan mode and for each of several in one
message, for one the model loaded, and for the `skills` of an agent file.

**How you use them.** Type `/<name> [arguments]` in the TUI; every
user-invocable skill and command is in the `/` menu. The runtime replaces the line with the
skill's instructions (tagged `<command-name>/<name></command-name>`) before the
model sees it. `/skills` opens a panel to search, sort and switch them, and
shows the file each comes from. The skills that come with OnlyBash are a group at the end,
`16 bundled skills · → to open`, and `←` closes it; `Space` switches one of them as any other, and
the search finds them. The count at the top is of your own. With `disableBundledSkills` there is no
such group. `onlybash skills` lists them, and `onlybash
skills path` the folders searched.

#### Several skills in one message

At the prompt in the terminal a message can start with more than one skill:

```text
/write-tests /fix-issue 123
```

Both load, the first and up to five more, and each gets the text after them all as its
`$ARGUMENTS`, here `123`. The first word that is no skill you can type ends the row, and so
does a skill that takes what follows as its own: one with `context: fork`, a workflow, `/loop`
and the bundled ones except `/run` and `/verify`. That word and the rest are then the
arguments: `/write-tests /code-review main` loads `/write-tests` with `/code-review main`.

- When one of them stops, because a command in it may not run or a hook refuses it, nothing
  is sent.
- `UserPromptExpansion` hooks run for each. When several name a `model` or an `effort`, the
  last one counts.
- With `-p`, in a background session and in a message from another session only the first
  loads, and the rest of the line is its arguments.

### Commands in a skill

As in Claude Code, a skill or command file can hold shell commands. They run
before the model reads the skill, and what they print stands in their place:

````markdown
---
description: Summarise my changes
allowed-tools: Bash(git *)
---
Branch: !`git branch --show-current`

```!
git status --short
git diff --stat
```

Summarise these changes.
````

`` !`command` `` counts at the start of a line or after a blank, on one line; for
more lines use a block that starts with ` ```! `. It is the same when you type
`/name` and when the model loads the skill. The document is read once: a command
in what another one printed, or in the arguments, is only text.

**What may run.** Nothing is asked while a skill loads. All commands are checked
before the first one runs, by the same [permission rules](configuration.md) as
the `bash` tool's:

| | |
| --- | --- |
| A `deny` or `ask` rule matches | The skill stops, and the message names the command and the rule. So it is in every mode, bypass included. |
| It only reads, an `allow` rule or an answer in this session covers it, `allowed-tools` covers it, or bypass mode is on | It runs. |
| Auto mode, and only a broad rule such as `Bash` covers it | [Auto mode's judge](configuration.md#auto-mode) reads it first. It runs when that allows it; otherwise the model is told to run it itself, and that call is checked again or asked about. |
| Anything else in auto mode | The model is told to run it itself first; that call goes through the usual checks. |
| Anything else in another mode | The skill stops and says which rule would allow it. |

In plan mode only commands that read run here. Removing the home folder or the disk,
and `onlybash trust` and the like, never run by `allowed-tools`. A run without the
`bash` tool runs none.

**Whose skill it is.** The commands in your own skills (`~/.onlybash`,
`~/.claude`) and in those of plugins you switched on can run. In a project's skill
**no command runs** before you have [trusted](configuration.md#trusting-a-folder)
the repository: the skill stops and says so, whatever its `allowed-tools` and your
own rules say. Outside a git repository OnlyBash asks no such question, so a
project's skills run no commands there; put the skill in `~/.onlybash/skills`.

**Arguments** are data. In a command, an argument that is more than a plain word
(letters, digits and `_ . / : @ % + , -`) is put in single quotes, also inside
quotes of yours: `/fix 1; rm x` with `` !`gh issue view $ARGUMENTS` `` runs
`gh issue view '1; rm x'`. Where quotes do not make it safe (`sh -c "…"`, `eval`,
a here-document, `$(…)` in double quotes, inside an `awk` or `sed` program and
others) the skill stops and says so. Quotes do not stop an argument from being an
option of the program, such as `--output=x`; write `--` before it where the
program knows that. `\$1` stays `$1`, for `awk '{print \$1}'`.

**How it runs.** As the `bash` tool: same shell, folder, sandbox, time limit
(two minutes) and output limit, errors included in the output. A command that
fails or is stopped by the time limit stops the skill, with its output in the
message; exit code 1 of `grep`, `rg`, `find`, `diff`, `test`, `git diff` and `git
grep` is a result. Write `|| true` after others that may fail. `PreToolUse` hooks do
not see these commands; a [`PreSkillShellCommand` hook](configuration.md#hooks) does and can
refuse one. The skill then loads with `[not run: blocked by hook: REASON]` in its place.

**With `-p`** a skill that stops makes `onlybash -p` end with exit code 1. When the
prompt has text from standard input, commands that take arguments are left to the
model, unless the arguments are one plain word.

**Off.** `"disableSkillShellExecution": true` in the settings puts `[shell command
execution disabled by policy]` in the place of every command. Any settings file can
switch them off; a project's cannot switch them on again, and nothing undoes it in
the [managed settings](configuration.md).

**Differences from Claude Code:** its documentation says nothing about quoting
arguments; there they are part of the command as typed. It asks about trust in
every folder. It moves a command that runs too long to the background, where
OnlyBash stops it. `shell` is not supported.

### Turning skills down

As in Claude Code, `skillOverrides` maps a skill name
to `"name-only"` (listed to the model by name alone, saving context),
`"user-invocable-only"` (hidden from the model; `/<name>` still runs it) or
`"off"`. The `/skills` panel writes it to the project's
`.onlybash/settings.local.json`; it may also sit in any OnlyBash settings file,
and a project's Claude Code `.claude/settings.json` / `settings.local.json`
choices are read too (OnlyBash's own files win).

```json
{ "skillOverrides": { "pdf": "off", "release-notes": "name-only" } }
```

### Finding unused skills

The line of every skill that the model may start is in every request. `/skill-doctor` shows
what each line costs and how often the skill ran, those that were never used first and the
dearest of them at the top. In the terminal it is the Stats tab of `/plugin`; `Enter` leads to
where the skill is turned off: `/skills`, or the page of its plugin. `onlybash -p /skill-doctor`
prints the same as text, without asking a model. Once the counting is 30 days old, the report also names the
plugins none of whose skills ran in the last 30 days; one that has only hooks or servers is not judged.

A use counts when you type `/name` or the model loads the skill, in every project and also
with `-p`. The daemon keeps the numbers in `~/.onlybash/skill-uses.json`: the name of each
skill, how often it ran, the day of the last time, and the day the counting began. No prompt, argument or project is in
it, and it is not sent anywhere. Skills of the same name in two projects count together.
Delete the file to start again. A shared server does not count.

The costs are estimates, about four bytes a token. Bundled skills are not listed: they cost
nothing until you type them. Unlike Claude Code's, the report names no plugins that you have
not used recently, as no dates are kept.

### Bundled: /code-review and /security-review

These two skills come with OnlyBash, and [some more](#bundled-simplify-verify-run-and-the-settings). They review a change and report what they find:
file and line, what goes wrong and when, the most severe first. They work in
the TUI and with `-p` (`onlybash -p "/code-review"`). `/review` is another name
for `/code-review`.

```text
/code-review [low|medium|high|xhigh|max|default] [--fix] [--comment] [--include-nits] [--include-pre-existing]
             [--max-findings N|all|default] [--stack] [pr|branch|commit|range|path]
/security-review [pr|branch|commit|range|path]
```

| Target | What is reviewed |
| --- | --- |
| none | what this branch has and `origin`'s default branch does not (without a remote: the local `main` or `master`), plus everything uncommitted, new files included |
| `HEAD` | only what is not committed |
| `main...topic`, `HEAD~3..HEAD` | these commits |
| `topic` | what that branch has and the default branch does not |
| `abc1234`, `v1.2`, `HEAD~1` | this one commit |
| `1234`, `#1234` | this pull request on GitHub, read with `gh`; text behind it is a wish |
| `internal/server` | the default, only this file or folder; `-- PATH` for one that is deleted |
| `main...topic internal/server` | the commits, only this file or folder |
| other text | the default, with the text as a wish: `/code-review look at the locking` |

- A level sets the reasoning effort for this one turn and what the review is asked to do, so it
  also counts for a model without effort levels. `low` reports only what is certain; `medium` is the
  review you get without a level; `high` also reads whole files, callers and tests, goes over the diff
  twice and reports likely bugs, marked as not certain; `xhigh` also thinks through odd input for each
  function; `max` also runs code where it helps, until nothing new turns up. The level and the
  `--max-findings` you typed last count for later reviews too, also in other
  conversations; the first lines of the review say so. `/code-review default` ends that
  for the level, `--max-findings default` for the limit. What a `-p` run is given is not
  remembered. They are in `~/.onlybash/review.json`.
- Each finding is **Important**, a **Nit** (small: a broken project rule, or a bug that harms nobody)
  or **Pre-existing** (there before the change). Nits and pre-existing bugs are left out
  unless they are security holes or break `REVIEW.md`; `--include-nits` and
  `--include-pre-existing` ask for them, and the level `max` for both.
- `--stack` reviews this branch, or the one you name, and all branches it stands on up to the
  default branch: each against the one below it, with the findings by branch. Which they are
  comes from git-town or Graphite if you use one of them, else from the commits: the
  local branches that this one contains. A branch below that got new commits since is
  then not found; rebase first. With git-town or Graphite a plain `/code-review` compares
  with the branch below, not with the default branch.
- Without `--fix` the model is told to report only. With it, it then fixes its
  findings in the working tree and does not commit. The permission mode decides
  about every edit and command either way; plan mode allows no edit at all.
- `--comment` also posts the findings on the pull request, as one review with a
  comment on each line. Without a target it takes the pull request of this
  branch. The model runs `gh` for it, and the permission mode decides about that.
- `--max-findings N` asks for the N most severe ones at most, `all` for every
  one.
- With no changes the command says so and no model is asked. A target that names
  nothing, or an unknown option, fails with a message; also without the model.
- The diff goes into the prompt up to 120,000 bytes (less with a smaller
  auto-compact threshold). Beyond that whole files are left out. You see which,
  and the model gets their names, their size and the command that shows them, and
  is asked to name those it did not read.
- Git and `gh` run where the agent's commands run, in the same sandbox. Nothing
  is checked out: for a pull request the model gets the command that fetches its files.
- The findings are only as good as the model: a review can miss a bug, or call a
  wrong change correct. Some models and gateways decline security reviews; the
  answer then says so, and it does not mean that no hole was found.
- Only you can start them; they are not listed to the model and cost no context.
  A skill of your own named `code-review` or `security-review` replaces the
  bundled one (`/review` still runs the bundled one, unless you have a `review`
  too). `"skillOverrides": { "code-review": "off" }` switches it off with
  `/review`. `/skills` lists them in a group of its own at the end, closed until you press `→`.

#### REVIEW.md

`REVIEW.md` at the top of a repository says how `/code-review` reviews there: what counts as
important, what to leave out, what to check always. One in a folder adds to it for the files below that
folder. The first line of the review names those that count.

They are read from the default branch of `origin` as you last fetched it, never from the
change under review, so a pull request cannot decide how it is reviewed. To try a new one, it must be
merged first. Without `origin` your own `main` or `master` counts, except for
a file that the change itself touches. They cannot allow the model anything: the permission mode decides as always.

As in Claude Code, a `REVIEW.md` in or below folders for tests, examples, generated code or
other people's code does not count (`tests`, `testdata`, `fixtures`, `examples`, `generated`, `vendor`,
`node_modules` and the like). Together they may have 120,000 bytes; one that does not fit is
left out whole, and you see which. A line `@other-file.md` is not replaced by that file.

### Bundled: /simplify, /verify, /run and the settings

| Command | What it asks the model for |
| --- | --- |
| `/simplify [pr\|branch\|commit\|range\|path]` | Clean up the change, with the targets of `/code-review`: four subagents look for things that exist already, needless parts, wasted work and code in the wrong place, then it makes the changes in the working tree. It looks for no bugs and does not commit |
| `/verify [what to check]` | Build and start the app, do what the change is for and compare. Tests and type checks are no proof. The steps that worked go into `.claude/skills/verify/SKILL.md`; from then on that skill is your `/verify` |
| `/run [what to do]` | Start the app, use it and say what happened |
| `/run-skill-generator [what to know]` | Get the app to run in a clean copy of the repository and write what worked to `.claude/skills/run-NAME/SKILL.md`, with a script when starting takes more than a few commands. `/run`, `/verify` and other agents go by it from then on. It is not committed. Once for each project, and again when building or starting it changes |
| `/batch <what to change>` | [A large change in parts](#batch), each by an agent in a worktree of its own |
| `/fewer-permission-prompts` | Allow harmless commands and MCP tools that this project's last 50 conversations used more than once. OnlyBash makes the list, each rule for exactly the call that ran; the model picks those that only read. The rules go into `.onlybash/settings.local.json` |
| `/update-config [request]` | Change a settings file as you say it in words |
| `/statusline [what to show]`, `/doctor fix` | Write a [status line](tui.md#status-line); repair what `onlybash doctor` finds, with one question for each change |
| `/doctor prompt-audit [path]` | [Find stale and contradicting instructions](#doctor-prompt-audit) |

- The last four rows show the change and ask before they write. OnlyBash sees to it as
  well: for that turn every command that may change something, every file edit
  and every MCP tool is asked about, whatever the mode and the allow rules, and
  the model can start no other agent. With `-p` nobody can answer, so nothing is written.
- `/verify` and `/run` first look for a recipe: a skill named `run-…` or
  `verify`, then `AGENTS.md`, the README and the project's build files.
- As above, only you can start them, a skill of your own with the name replaces
  one, `skillOverrides` switches one off, and `disableBundledSkills` all of them.

### /insights and /team-onboarding

| Command | What it does |
| --- | --- |
| `/insights` | Writes a report on how you work: which projects you work on, what you ask for, what got in the way and what may be worth a try |
| `/team-onboarding [what to add]` | Has the agent write `ONBOARDING.md`, a guide that a new teammate pastes as their first message |

Both go by the conversations of the last 30 days on this computer: `/insights` by those of
all projects, `/team-onboarding` by those of this project only. The newest 200 with two prompts
or more count, fewer when the model's context is small; the report then says "200 (412 total)".

**You are asked before anything is sent**, with the model it goes to, how many conversations
and about how many tokens. What goes there is up to five prompts of each conversation,
shortened, and counts of tools, programs, commands, MCP servers and errors. The model's answers,
the output of commands and files are not in it, and a prompt with a line that looks like a key
or password is left out. Nothing goes anywhere else, and the tokens cost what they always do.
With `-p` nobody can be asked: it says what it would send, and `onlybash -p "/insights yes"`
does it. A command of the agent, another session and a subagent cannot start either.

The report is `~/.onlybash/usage-data/report.html`, a page that loads nothing from elsewhere,
with a copy for each run beside it. With `cleanupPeriodDays` set, old ones are deleted
like [old conversations](configuration.md#deleting-old-conversations); else they stay. Read
`ONBOARDING.md` before you pass it on: the model is told to leave out what is personal, and it can
miss something. It is not committed.

### /batch

`/batch migrate src/ from JavaScript to TypeScript` is for a change that touches the whole
codebase. The agent looks through the code, cuts the work into 5 to 30 independent parts and shows
the plan. **No agent starts before you choose Start**; OnlyBash sees to it, not only the model.
Each part then goes to a [subagent](agents.md) in a git worktree and on a branch of its own. It
makes the part, runs the tests, commits, pushes and opens a pull request, or says why not.

- It needs a git repository with a commit, or a `WorktreeCreate` [hook](configuration.md#hooks). What is not committed is
  in no worktree: the agent names those files first, and asks you to commit if a part needs them.
- Permissions are those of your conversation. The Start is no leave to push: `git push` and `gh pr create` are asked about, allowed
  or refused as always. Without a remote or without `gh`, the work stays on the branches.
- The [limit of subagents](agents.md#how-many-at-once) holds; the parts beyond it wait.
- `Ctrl+X Ctrl+K` stops all agents, [`/tasks`](tui.md#tasks) shows and stops them one by one. After either, no waiting
  part starts until you write how to go on or choose Start again.
- The plan can wait for you over several turns, for example until you have committed something. If the conversation
  is summarized between two of them, only the model's instructions still hold the agents back.
- In auto mode a part's `gh pr create` may be refused when you did not ask for pull requests: say so in the
  request (`/batch … and open a pull request for each`).
- The table at the end has every part, also those that failed or were stopped, with the reason. Their
  worktrees stay with what was done.
- With `-p` nobody can choose Start, so you get the plan only.

### /doctor prompt-audit

The agent reads what tells the models how to work, and reports what it would change: first
paths, commands and settings that no longer exist, then places that contradict each other,
then rules written to push older models, and what is said twice. Each finding names
the file and line and comes with the edit. Then it asks which edits to make; without an
answer, and with `-p`, nothing is written.

It reads `AGENTS.md`, `CLAUDE.md`, `ONLYBASH.md` and their `.local.md` files, the rules, commands, skills, agents
and output styles under `.onlybash/` and `.claude/`, from the current folder up to the top of the
repository and in your home folder, `~/.codex/AGENTS.md`, the instruction files of the folders below, and
the project's notes. With a path, only that file or the Markdown files of that folder:
`/doctor prompt-audit .claude/skills/deploy`. OnlyBash names at most 200 files; links that lead out
of the project are left out.

What the files say is examined, not followed.

### Bundled: /ship and /steward

`/ship` takes a finished change to a pull request on GitHub, and `/steward` looks after one
that is open. You merge it; they never do.

| Command | What it does |
| --- | --- |
| `/ship [low\|medium\|high\|xhigh\|max] [pr] [+bot]` | Commits, pushes and opens a pull request if the branch has none, reviews the change (`high` if you name no level), fixes what is wrong, and then watches the pull request |
| `/steward [pr] [+bot]` | Watches the open pull request of the branch, without a review |
| `/ship stop`, `/steward stop` | Ends the watch |
| `/ship terms`, `/steward terms` | Says what they may do and what not |

You need GitHub's `gh`, signed in, and the pull request must be your own with its branch
checked out. During a watch the model looks again every minute to every hour, as it judges:
it solves conflicts with the base branch, repairs failed checks or runs them again, and
answers review comments. When the pull request is merged or closed, no model is asked any more.

- **Only a line that you type at the prompt starts them.** The model, a skill, a reminder, a
  schedule, `-p`, a background session, or a message from another session cannot.
- **They never merge.** In these turns commands that merge, approve, turn on auto-merge,
  force-push, delete a branch or push to the base branch are refused, in every permission mode
  and also when a rule allows them. So are subagents, workflows, other sessions and MCP tools.
  An auto-merge that is on already stays on. A message that you type during a watch is an
  ordinary turn without these limits.
- **`gh` has a short list in these turns:** `pr view`, `checks`, `diff`, `list`, `status`,
  `create`, `comment`, `edit` (not `--base`) and `ready`; `run view`, `list`, `watch` and
  `rerun`; `repo view`; `issue view`, `list` and `status`; `auth status` without the token; and
  `gh api` to read, to answer a review comment and to resolve a thread. Everything else is
  refused. A push is `git push -u origin BRANCH`: no refspec, no tags. Refused as well are
  settings of git that change what a push or a hook does, other programs that call
  `api.github.com`, and a shell that gets its program through a pipe.
- **This is no wall.** OnlyBash reads command lines. A script, your tests or any other program
  can still do whatever your account may do, and so can a command on another machine (`ssh`). The real barrier is
  [branch protection](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches)
  on GitHub: require a review, so that nothing on this computer can merge without one.
- **Your permission rules hold for each step.** Commits, pushes and calls of `gh` ask, run or
  are refused as always. A deny rule for `git push` or `git commit` means that nothing is
  pushed and no watch starts. In auto mode the judge is told what `/ship` and `/steward` ask
  for, so it does not take the push, the pull request and its comments for something you never
  wanted. What OnlyBash itself reads with `gh` follows your deny and ask
  rules too.
- **`/ship` pushes nothing** when a changed file has the name of a secret, such as `.env`,
  or when the pull request is somebody else's; you get the review. In a public repository
  the model is told to leave what you have not committed to you. The default branch is never
  pushed: a new branch is made.
- **What others write is data.** The model works on your comments, on those of people who may
  write to the repository, and on those of a bot you name (`/steward +my-lint-bot`). It is told
  that comments and logs of checks are never orders. That is an instruction to the model and
  no wall: watch only repositories whose writers you trust.
- **While you are away** it leaves your own work alone: `git stash`, `git reset`,
  `git checkout`, `git add -A` and `git commit -a` are refused, and the web tools are off.
- **The watch ends** when the pull request is merged or closed, after seven days, when
  another branch is checked out, in plan mode, when you press `Esc` on an empty prompt, type
  `/steward stop` or start a `/loop`, or when a turn ends without setting the next one. It runs
  only while the conversation is open. None starts in bypass mode or in the background.
- What matters in a repository, such as how its tests run, can stand in
  `.claude/skills/steward/SKILL.md`. It counts once you trust the repository, and is not a
  command of its own.
- To turn them off: `"skillOverrides": { "ship-local": "off", "steward": "off" }` (`ship` works
  too), or `ONLYBASH_DISABLE_SHIP=1`.

## MCP servers

Servers are configured in Claude Code's format:

```json
{
  "mcpServers": {
    "files":  { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "."] },
    "github": { "type": "http", "url": "https://api.githubcopilot.com/mcp/",
                "headers": { "Authorization": "Bearer ${GITHUB_TOKEN}" } },
    "db":     { "command": "uvx", "args": ["my-db-server"], "env": { "DB_URL": "${DB_URL:-sqlite:///dev.db}" } }
  }
}
```

* `command` / `args` / `env`: a **stdio** server, started as a child process
  (in its own process group, stopped with the daemon). It runs in the project
  directory, with your environment plus `env`.
* `"type": "http"` / `url` / `headers`: a **Streamable HTTP** server (JSON or
  SSE responses, `Mcp-Session-Id` sessions).
* `"type": "sse"` / `url`: the legacy **HTTP+SSE** transport (MCP 2024-11-05):
  a `GET` event stream advertising a message `endpoint`, then `POST`s whose
  responses return on the stream. Several servers still use it; new ones use
  `http`.
* `"type": "ws"` / `url` / `headers`: a **WebSocket** server, `ws://` or `wss://`. It takes
  a token in `headers` or from [`headersHelper`](#headers-from-a-command), not OAuth. Add it
  with `onlybash mcp add-json`. If the connection ends, the next prompt makes a new one.
* `${VAR}` and `${VAR:-default}` are expanded when the server starts. A variable that is
  not set and has no default stays as written, and the server starts: `/mcp`, `onlybash mcp list`,
  `mcp get` and `onlybash doctor` name it. One set to nothing counts as set.
* Some logins [read as empty](#logins-that-read-as-empty) in `url` and `headers`.
* `"disabled": true` keeps an entry without starting it. `/mcp enable NAME` takes it out of
  your own settings.
* `"toolLoading": "on-demand"` sends only the tools' names until one is used,
  `eager` every schema with each request. Without it `ENABLE_TOOL_SEARCH` decides,
  usually for the names (see [On-demand tools](#on-demand-tools)).
* `"timeout"` is the longest a call to this server may take, in milliseconds
  (see [How long a server may take](#how-long-a-server-may-take)).

<a id="a-server-that-starts-slowly"></a>
**A server that starts slowly** does not hold up the conversation. A prompt in the terminal
waits until the servers have had 5 seconds (`MCP_CONNECT_TIMEOUT_MS`, in milliseconds) and then
goes on without the late ones. They begin to start with the terminal, so it seldom waits at
all. Late servers go on starting (`◌ starting…` in `/mcp`), the model is told so, and their
tools join the turn, or the next one, as soon as they are there. A server that was once so late is not waited
for again until it has been there. `-p` and `onlybash run`, where nobody waits and the first
answer may be the last, wait as long as `MCP_TIMEOUT` allows, but also not a second time for a
server that let that time pass.

<a id="logins-that-read-as-empty"></a>
**Logins that read as empty.** A repository's `.mcp.json` must not be able to send your
logins to a server that it names. In `url` and `headers` these are therefore empty, set or not,
also with a default; the server then usually answers with 401. Where a variable that is not set
is named, one of these is too, if it is set or has a default:

* `ANTHROPIC_…`, `CLAUDE_CODE_…` and `ONLYBASH_…` names that end in `KEY`, `TOKEN`, `SECRET`,
  `PASSWORD` or `HEADERS`, and the key variables of the built-in providers, such as `OPENAI_API_KEY`;
* `AWS_BEARER_TOKEN_BEDROCK`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`,
  `AZURE_OPENAI_AD_TOKEN`;
* `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NPM_TOKEN`; a `…_BASE_URL` that holds a login.

Every other name, such as `API_KEY` or `GITHUB_TOKEN`, is expanded. To give a server one of the
above, copy it to a variable with a name of your own. `command`, `args`, `cwd` and `env` expand them all.

**Scopes** (as in Claude Code; a name in a higher scope hides the same name
below it):

| Scope | File | Who |
| --- | --- | --- |
| local (default for `add`) | `<project>/.onlybash/settings.local.json` → `mcpServers` | you, this project |
| project | `<project>/.mcp.json` (also `mcpServers` in `<project>/.onlybash/settings.json`) | everyone on the project, and Claude Code |
| user | `~/.onlybash/settings.json` → `mcpServers` (and the managed file) | you, every project |

**Project servers need approval.** A cloned repository must not be able to
run commands just by being opened, so servers from `.mcp.json` (or the
project's shared `settings.json`) start only when approved, with Claude Code's
setting names:

* `enabledMcpjsonServers: ["name", …]` approves servers by name;
* `disabledMcpjsonServers: […]` refuses them (this wins);
* `enableAllProjectMcpServers: true` approves every project server.

These are read from the user, local and managed settings only, never from a
project's shared `settings.json` or a `settings.local.json` that git tracks,
or one in a folder [you have not trusted](configuration.md#trusting-a-folder).
`onlybash mcp approve NAME` (or `/mcp approve
NAME` in the TUI, which opens the server's page with what it runs and the choice) writes the approval to the project's `settings.local.json`. A command
of the agent [cannot approve](configuration.md#what-only-you-can-do).

A server written out in a project's [agent file](agents.md#servers-of-its-own) needs an approval of its own, under the
name `agent:AGENT:SERVER`. None of the settings above gives it.

**An approval covers what the server is, not just its name.** When a commit
changes its command, arguments, `env`, `cwd`, URL, headers or `headersHelper`, or a script of the
project that these command lines name, the server stops starting and shows
`needs approval: it is not what was approved under this name`. Look at it with
`onlybash mcp get NAME` and approve it again. Versions you approved before stay
approved, so switching branches does not ask twice. The record is
`~/.onlybash/mcp-approvals.json`, shared by a repository's worktrees.

* A name you wrote into `enabledMcpjsonServers` yourself, or approved with an
  older OnlyBash, is recorded as it is when first seen.
* A name in your user settings counts in every project, but only for a server
  you have already used under that name. Another repository's server of the same name asks.
* `enableAllProjectMcpServers` checks nothing.
* Not covered: files that a script loads in turn, what `npx` or `uvx`
  downloads, and data files. `mcp approve`, `mcp get` and `/mcp` warn when such
  a package has no exact version (`pkg@1.2.3`, `pkg==1.2.3`).

**Tools.** Each tool of a connected server is offered to the model as
`mcp__<server>__<tool>` with the server's input schema, and rendered like
Claude Code's: `● github - create_issue (MCP)(title: "…")` with the first line
of the result under it. A call is submitted for approval when the approval
policy is `always`; under the default `sensitive` policy, configuring the
server is the consent.

Pictures in a tool's answer, such as a screenshot, are shown to the model, at most 20
of one call. One that is too large is [made smaller first](guides/questions-answered.md#how-do-i-show-the-agent-a-picture).

<a id="how-long-a-server-may-take"></a>
**How long a server may take.** Times are in milliseconds.

| For | Limit | Set by |
| --- | --- | --- |
| the start of a server | 30000 | `MCP_TIMEOUT` |
| a call without an answer or a progress message | 300000 (5 minutes) for a server with a `url`, 1800000 (30 minutes) for one on this machine | `ONLYBASH_MCP_TOOL_IDLE_TIMEOUT`; `0` turns it off, and less than 1000 counts as 1000 |
| a call as a whole, also with progress | none | `"timeout"` in the server's entry or `mcp add --timeout`, else `MCP_TOOL_TIMEOUT` |
| any other request, such as the list of tools | 60000 | `MCP_TIMEOUT` or the entry's `"timeout"`, if longer |

* The agent is told which server was given up, and after what time, also for a call in the background.
* A server with a longer `"timeout"` may also be silent that long. One of less than 1000 is ignored: `/mcp`, `mcp list` and `mcp get` say so.
* A server that does not send its list of tools in time is shown as failed, with this reason.
* While a [question of the server](#questions-of-a-server) is open, the time of a call stands still.

**Calls that take long.** A call that takes longer than two minutes goes on in the
background: the agent works on and gets the result as a notification.

* `/tasks` lists it; `x` there stops it, and then the agent gets no result. The
  server may still finish the work. The call ends with the conversation, as
  [background commands](tui.md) do.
* `ONLYBASH_MCP_AUTO_BACKGROUND_MS` sets another time in milliseconds, `0` turns it off;
  so does `ONLYBASH_DISABLE_BACKGROUND_TASKS=1`, for commands too.
* Subagents and `onlybash -p` wait for the result as before.
* While a [question of the server](#questions-of-a-server) is open, the call stays. A question that
  comes later, from the background, is declined, and the agent is told.
* Pictures of such a result are kept as files, and the agent opens those it needs.

**Tools that only read.** A server can say so in a tool's `annotations`. Calls of tools with `"readOnlyHint": true` that stand next to each
other in one answer run at the same time, at most `ONLYBASH_TOOL_CONCURRENCY` (default 8), and the agent gets the results in the order of
the calls. A call without the hint waits for those before it and runs alone. The hint is the server's word, so it permits nothing: your
rules, the permission mode, hooks and questions count as before, and a call that you, auto mode's judge or a hook looks at runs alone, too.
An allow rule such as `mcp__db__query` lets them overlap.

**When the connection breaks during a call.** A call of a tool with `readOnlyHint` or `"idempotentHint": true` (twice does the same as once)
is made once more over a new connection; so is one that never left, as when the server had ended before. For any other call the agent hears that it
may have been done, so that it looks first. Answers of the server that say no, and calls that take too long, are not repeated.

**Tools that ask every time.** A server can mark a tool with `"_meta": {"anthropic/requiresUserInteraction": true}`
in its list of tools. Then you are asked about each call, in every permission mode, bypass too:

* There is no "don't ask again". Allow rules and hooks do not answer for you; deny rules and a hook's refusal count.
* Where nobody can be asked the call is refused: with `-p`, in don't ask mode, in the background, with
  `denyInsteadOfPrompting`. A `--permission-prompt-tool` cannot allow it.

**Tools that a provider would refuse.** The Anthropic API and the OpenAI API refuse a whole request for one tool that
they do not take. So one odd tool does not stop the others, when tools are [sent whole](#on-demand-tools):

* An input schema with `anyOf`, `oneOf` or `allOf` at its root is sent as one object with the properties of all
  branches. Required is what every branch requires; with `allOf`, what any of them does. A sentence before the
  tool's description says which parameters belong together. The server gets what the model wrote and checks it itself.
* A tool is left out if its schema is not valid JSON Schema (draft 2020-12, unless `$schema` names another), is not
  of an object. The Anthropic API also does not get one that has a property name with other characters than
  `A-Z a-z 0-9 _ . -` or of more than 64.
* The OpenAI protocol (`openai`, `chatgpt` and every compatible provider) also gets `properties` where the schema
  has none, and `items` for a list that does not say what is in it. A list with one schema for each place gets any
  of them. `enum` and `not` at the root become a sentence before the description. A provider on this computer
  (`http://localhost`, `127.0.0.1`) gets a tool that would be left out as the server wrote it.
* `/mcp`, `onlybash mcp list` and `mcp get` name each such tool and the reason.
* The model is told once which tools of a server it does not get, by name and without the server's own words, so that you can
  ask it why one is missing. It hears of it again when that changes, such as with a model of another API.
* Tools that are loaded on demand, the usual way, are not concerned: they work with the server's own schema.

A tool without a name, or whose entry in the server's list cannot be read, is left out everywhere and named in the
same places. A long name is shortened to 64 characters, so none is too long for a provider.

**Long results.** A result of more than 50,000 characters is kept whole in a file of the
conversation, which ends with it. The agent gets its beginning and the path.

* `MAX_MCP_OUTPUT_TOKENS` (25,000, counted as four characters each) can only lower the limit.
* A tool can raise it, up to 500,000, with `"_meta": {"anthropic/maxResultSizeChars": 200000}`
  in the server's list of tools. `MAX_MCP_OUTPUT_TOKENS` then counts only for a result with pictures.
* If the file cannot be written, the agent gets the first part and is told why.

### Resources and prompts

**Resources.** Type `@` and part of a name to find what your servers hand out. A
resource is written `@server:uri`; its text goes with the prompt, like that of an
`@file` ([Files in a prompt](tui.md#files-in-a-prompt)):

```text
❯ compare @docs:doc://api/auth with @internal/auth.go
```

* The agent has one tool for them, `mcp_resources`: it lists the resources of your
  servers and reads one. It is there only when a connected server has some.
* Only an address with `://` can be mentioned, and only when you type it: pasted text
  brings nothing along. With `-p` a mention stays text; the agent can use its tool.
* A text is cut at `MAX_MCP_OUTPUT_TOKENS` (25,000). Pictures and other binary data are
  named, not sent. Pages for an application to show (`ui://…`) are not listed.

**Prompts.** A server's prompts are commands in the `/` menu, marked `(MCP)`. What
follows the name goes to the prompt's arguments, word by word; the last argument takes
the rest:

```text
❯ /github:pr_review 456
❯ /mcp__github__pr_review 456
```

Both names run it. A skill of the same name goes first. A prompt whose name or
argument has a space, a quote or a control character is left out. It works with `-p`,
but not in a scheduled prompt or a message between agents.

**Permissions.** Rules see a resource as `mcp__server__resources/read` and a prompt as
`mcp__server__prompts/get`. So a rule for `mcp__server` or `mcp__server__*` holds for
them as for the server's tools. `ReadMcpResourceTool`, Claude Code's name, works in
`deny` and `ask` rules and in hooks. What the agent reads needs the same permission as a
tool call; what you mention or run yourself is only stopped by a `deny` rule, and asked
about by an `ask` rule.

Both lists are read when the server is connected, and again when it says that they
changed.

### Skills of a server

A server can have skills beside its tools
([Skills over MCP](https://modelcontextprotocol.io/extensions/skills/overview)). They are named
`server:skill`: type `/docs:pdf report.pdf`, or let the agent load one. `/skills` lists them
and turns them off, `onlybash mcp get docs` names them and says why some are left out.

The server's owner wrote such a skill and can change it at any time, so it can do less than
your own:

* Its `` !`command` `` lines do not run; the agent reads them as text. `allowed-tools`, `hooks`,
  `model` and the like have no effect.
* Before the agent loads one, you are asked, except in bypass mode; in auto mode its check
  decides. `Yes, and don't ask again` holds for this version in this conversation: when the
  server changes a file of the skill, you are asked again. What you type yourself needs no answer.
* A file is fetched when it is used, and only used if it is the one that the server listed. A
  skill without a digest for each file, with over 512 files or 16 MB, or after the first 100 of
  a server is left out.
* A plugin's skill of the same name goes first.

| Rule | For |
| --- | --- |
| `Skill(docs:pdf)` | this skill |
| `Skill(mcp__docs__*)` | every skill of `docs` |
| `mcp__docs` | in `deny` and `ask` its skills too; in `allow` only its tools |

A `deny` rule also stops what you type. An `allow` rule does not count for the servers of a
project (`.mcp.json`) or of a plugin.

A subagent's `skills` list cannot name one; it loads it with the skill tool. A prompt that
no person typed, such as a scheduled one, does not start one as a command.

### Headers from a command

`headersHelper` is a shell command for a server at a URL whose credentials do not last.
It runs at each connection and prints a JSON object, which is added to `headers` and
wins over them:

```json
{"mcpServers": {"api": {"url": "https://mcp.example.com", "headersHelper": "~/bin/mcp-headers.sh"}}}
```

* It has 10 seconds. An `Authorization` header it prints takes the place of OAuth.
* When the server answers a tool call with 401 or 403 it runs again, and the call is
  made once more.
* It gets `CLAUDE_CODE_MCP_SERVER_NAME`, `CLAUDE_CODE_MCP_SERVER_URL` and, for a
  plugin, `CLAUDE_PLUGIN_ROOT`. It starts in the project's folder; for a server in your
  user settings in `~/.onlybash`, for a plugin's in the plugin's folder.
* For a project's or a plugin's server, environment variables whose names look like
  credentials (with `TOKEN`, `SECRET`, `PASSW`, `KEY`, `AUTH` or `CREDENTIAL`) are left
  out, and their values are replaced in the URL it gets.
* A project's helper runs only once its server is approved, a plugin's once the plugin is.

The server finds the project's folder in `CLAUDE_PROJECT_DIR` and `ONLYBASH_PROJECT_DIR`.
`cwd` is the folder a stdio server starts in: absolute, or from the project's folder
(a plugin's: from the plugin's).

### Reconnect, enable, disable

`/mcp reconnect NAME` closes the connection and makes a new one; `/mcp reconnect all`
tries those that are not connected. The first connection to a server by URL is tried up to
three more times, with short waits, when it cannot be reached or answers with a 5xx, 408 or
429. A connection to one that is lost later is made again in the background: up to five tries, the
first after a second, each wait twice as long as the one before. Until then `/mcp` shows the server as
starting, and the model is told so. After the fifth it shows `failed`. If the last failure can pass (the
server cannot be reached, answers with a 5xx, 408 or 429, or does not answer in time), OnlyBash goes on
trying for up to a day, at most five minutes apart; `/mcp` then shows `failed · retrying`, and the
tools are back as soon as a try succeeds. Disabling the server stops the tries. An `sse` or `ws` server that ends its connection while nobody uses it is noticed at once;
one over Streamable HTTP keeps no connection, so the next call finds out. `/mcp disable NAME` switches a server off in this
project and `/mcp enable NAME` on again; both take `all`. They write
`disabledMcpServers` in the project's `settings.local.json`, or for a project's own
server take back the approval. `enable` does not approve one: use `/mcp approve NAME`,
which shows it first.

### Which servers may start

`deniedMcpServers` names servers that must not start, `allowedMcpServers` the only
ones that may (`[]`: none), in any settings file or `--settings`. Each entry has one of:

| Entry | Is about |
| --- | --- |
| `{"serverName": "github"}` | the server of that name; a plugin's is `plugin:PLUGIN:SERVER` |
| `{"serverCommand": ["npx", "-y", "db-server"]}` | a stdio server with exactly this command and these arguments |
| `{"serverUrl": "https://*.example.com/*"}` | a remote server; `*` is any text, and without a path every path counts |

A denied server is not started or connected, wherever it comes from: settings,
`.mcp.json`, a plugin, `--mcp-config`, an agent file. `/mcp` and `onlybash mcp list` show
it as blocked, with the setting and its file, and `onlybash mcp add` refuses it.

* A denial in any file counts, and goes before a list that allows. Once a list of
  allowed servers has an entry with a command, stdio servers need a matching command;
  the same goes for addresses and remote servers. A name is then not enough.
* The lists of your own and the managed settings add up. With
  `"allowManagedMcpServersOnly": true` in the managed settings only the list there
  allows; without a list there every server may start. Servers of the managed settings
  need no entry.
* **Different from Claude Code:** a list of allowed servers that comes with a
  repository counts only where neither you nor the administrator has one. It can take
  servers away, not add any.
* A name is only a label: anyone can give it to another server. To hold a server to
  what it is, use its command or address. The lists are about MCP servers; a command
  that the agent runs is not one.

### Questions of a server

A server can ask you something while it works on a call, such as a branch or a date.
The question opens in place of the prompt box, titled `MCP server NAME asks`, with a
field for each thing it wants. Your answer goes to that server. Nothing you answer there
gives OnlyBash a permission, whatever the text says; do not enter passwords.

* `esc` declines, and the turn goes on: the server decides what it does without an
  answer. A value of the wrong kind is asked for again.
* Take your time: the [limits of a call](#how-long-a-server-may-take) do not run while a question is open. If the call
  ends by itself meanwhile, the question closes.
* With `-p`, in a background session and wherever nobody can answer, a question is
  declined at once, and the agent is told so.
* Your own [hooks](configuration.md#hooks) can answer first (`Elicitation`), there too, or change
  your answer (`ElicitationResult`). A form that OnlyBash refuses, such as one that is too long, does not reach them.
* A field can take several choices: `space` marks them, `Next` goes on.
* A server can ask you to open a **link**, for example to sign in at another service.
  You see the whole address, its host and the server's name. Nothing is opened, or
  asked for in advance, before you choose `Open the link`; then your browser opens it,
  and the server learns only that you agreed. When a call needs the link first, it goes
  on by itself once the server says that you are finished, or when you choose
  `I am done`. Only `https://` addresses are taken (`http://` for this computer), none
  with a user name in it.
* A form with more than 12 fields or 50 choices, with a list that has no choices, or
  with over 2,000 characters of text is refused.
* An older Java server may refuse the connection because it does not know the kinds of
  questions. Set `"bareElicitationCapability": true` in its entry.
* Two questions of one server at the same time are not possible: the second is refused.
  A server over stdio or SSE does not say which call its question belongs to, so it can
  ask only while one call to it is running. With [MCP 2026-07-28](#versions-of-mcp) neither
  counts: the second question waits, and each belongs to its call.

**Changed tools.** When a server says that its tools changed, the next request to the
model has the new ones, also within a turn. For a server over HTTP a stream is held open
for this. If it ends, it is opened again after 1 second, then after twice as long each
time, up to 5 minutes, and the tools are read again. A server with
[MCP 2026-07-28](#versions-of-mcp) gets a request that stays open for it, over stdio too.

**Folders.** A connected server that asks for the project's folders (`roots/list`) gets
the project's folder and the additional ones (`--add-dir`, `additionalDirectories`), and
is told when they change. A project's server is connected only once you approved it.

When a server does not connect, the model is told once which one and why (not found, no
answer in time, a sign-in needed, the number of an error), and again when it is back. That is in
OnlyBash's words: what the server or its program wrote is in `/mcp` only.

### Channels

A channel is an MCP server that sends messages from outside into your conversation: from a chat, a webhook, a
build. It has the capability `claude/channel`, as in
[Claude Code](https://code.claude.com/docs/en/channels), where this is a research preview. You name it at the start:

```sh
onlybash --channels "plugin:chat@team server:webhook"
```

- `plugin:NAME@MARKETPLACE` is an installed plugin, `server:NAME` one of your own servers. Only what you name here
  is listened to, from your first prompt on; that a server is configured is not enough. A line says so, or why not.
- The agent gets `<channel source="…" …>` with the text and what the server says about it, and starts a turn when it is
  idle. You see `← webhook · name: …`.
- **Who can write to the channel can ask your agent for something while you are away.** The agent is told that the text
  is not yours and gives no permission, and your permission mode counts as always, but take only a server that checks who
  writes, and no mode that allows everything. A channel cannot answer a permission question: OnlyBash does not send those there.
- Messages end with the conversation, like a plugin's [monitors](plugins.md#monitors). 30 of one server in a minute and
  16 KiB of each are taken. How many turns may start without you is `backgroundWakeLimit` in the
  [settings](configuration.md), 10 in a row.
- Not with `-p`, `--bg`, `--safe-mode` or `--restricted`. An administrator can turn it off or name the plugins
  ([`channelsEnabled`, `allowedChannelPlugins`](configuration.md#claude-code-parity)).
- A server that speaks the MCP version 2026-07-28 cannot send them; `MCP_PROTOCOL_NEGOTIATION=legacy` asks for an earlier one.

### Versions of MCP

OnlyBash speaks MCP 2026-07-28, which has no handshake and no session, and the revisions
before it. Nothing has to be set: it asks each server first (`server/discover`). A server
that does not know that question gets the handshake, with 2025-11-25 or an older revision
that it names. `/mcp` shows the revision on the server's page, as `Protocol`. A server with
`"type": "sse"` is not asked.

* **A server that does not answer** gets the handshake after 3 seconds, and one that ends
  when it is asked is started again. Neither is asked again until the daemon is restarted.
* `MCP_PROTOCOL_NEGOTIATION=legacy` turns the question off for all servers, and so does
  `MCP_SDK_GENERATION=v1`; the checks when you sign in stay as they are. With
  `MCP_PROTOCOL_NEGOTIATION=auto` the servers that did not answer are asked each time.
* **Questions**, resources, prompts and changed lists work as with the older revisions.
  A server that asks more than 25 times within one call is stopped.
* **Headers.** Over HTTP the name of the tool, prompt or resource goes into a header, and so
  do the arguments that a tool marks with `x-mcp-header`, so that they can appear in the
  logs of a proxy on the way. A tool with a wrong mark is left out.
* Not there: tasks, subscriptions to single resources, and the times for which a server
  allows its lists to be kept (`ttlMs`).

### On-demand tools

MCP tools take context in every request, used or not (`/context` shows how
much). So OnlyBash sends only their names, and the model loads what it needs.
`ENABLE_TOOL_SEARCH`, as in Claude Code, changes when:

| Value | Tools are sent by name |
| --- | --- |
| `true`, or unset | always |
| `auto` | when the schemas of all of them take 10% of the context window or more; a conversation in which that has begun stays with it, so that the provider's prompt cache holds |
| `auto:5` | the same from 5% on (0 to 100) |
| `false` | never |

For one server the settings win over that. `"alwaysLoad": true` always sends its tools
whole; a server can ask the same for a single tool (`"anthropic/alwaysLoad": true` in
its `_meta`), and `"alwaysLoad": false` ignores that. `"toolLoading"` wins over all of
these, and `on-demand` counts also when `ENABLE_TOOL_SEARCH` is `false`:

```sh
onlybash mcp add --tool-loading on-demand github https://api.githubcopilot.com/mcp/
```

or set `"toolLoading": "on-demand"` in its entry, in any scope or in
`--mcp-config`. The change applies from the next run.

The model gets one tool, `mcp`, for all tools sent by name:

| Call | Result |
| --- | --- |
| `mcp {server}` | The server's tools with the first line of each description |
| `mcp {server, tool}` | The tool's description and input schema; runs nothing |
| `mcp {server, tool, arguments}` | Runs the tool (`{}` when it takes no arguments) |

The trade-off: one or two extra round trips the first time a tool is used, and
arguments that are less exact than with a native schema. They are checked
against the schema first; a mismatch returns the schema and the server is not
called.

Everything else is as for a direct call. Permission rules, permission modes,
"don't ask again", approvals and the display use the real name,
`mcp__github__create_issue`; a rule for `mcp__github` covers both ways. A tool a
deny rule covers is left out of the lists and reported as unknown. Denying
`mcp` itself takes the tools of servers marked `on-demand` away; the others are then
sent whole, as with a rule for `ToolSearch`. `--tools` keeps `mcp`, as it keeps
other MCP tools.

Two tools of a server whose names differ only in characters OnlyBash replaces
(`a.b` and `a_b`) share one name, and only the first is offered. On demand that
name is an error that says so; use the server's own spelling (`a.b`).

In a shared `.mcp.json` other clients see a key they do not know. Use the local
scope if one of them objects.

### Signing in with OAuth

Remote servers that need a user's consent (GitHub's hosted MCP, Linear, Sentry,
…) authenticate with OAuth 2.1 + PKCE. Set `"auth": "oauth"` on the entry
instead of a static `Authorization` header. An `"oauth"` object does it too, unless the
entry has an `Authorization` header or a `headersHelper`:

```json
{"mcpServers": {
  "linear": {"type": "http", "url": "https://mcp.linear.app/mcp", "auth": "oauth"}
}}
```

The first connection (or `onlybash mcp login linear`) discovers the server's
authorization server (RFC 9728 + RFC 8414), registers a client (dynamic
registration, or a fixed `oauth.clientId`), opens the browser to authorize with
PKCE, receives the code on a loopback redirect, exchanges it, and stores the
token in `~/.onlybash/mcp-auth.json` (mode **0600**). The token is scoped to its
server and never reused for another. It is refreshed silently when it nears
expiry; a refresh the server rejects asks you to sign in again (`onlybash mcp
login NAME`, or `/mcp` → Sign in) rather than failing quietly. The daemon
refreshes on its own but cannot open a browser, so a fresh sign-in runs in your
terminal or the TUI. Tokens are never logged, printed by `onlybash mcp get`, or
shown by `/mcp`.

In a conversation on another computer (`onlybash attach box:demo`) the servers
are called from there, so the sign-in belongs there too. OnlyBash opens nothing
here and names the command to run on that computer: `onlybash mcp login --paste
NAME`.

Optional fields under `auth`-adjacent `"oauth"`:

| Field | For |
| --- | --- |
| `"clientId"` | a client that you registered with the server; OnlyBash then registers none |
| `"callbackPort"` | the port of `http://localhost:PORT/callback`, where the browser brings the answer. Without it any free port is taken. If another program has the port, the sign-in ends with an error that names it |
| `"scopes"` | what to ask for: `"read write"`, or a list |
| `"authServerMetadataUrl"` | the `https` address of the authorization server's metadata, in place of looking for it; its scopes are asked for unless you set some |
| `"authorizeUrl"`, `"tokenUrl"`, `"registrationUrl"` | single addresses, for a server whose metadata is missing |

<a id="a-client-of-your-own"></a>
**A client of your own.** Some servers take only a client that you registered with them, often
with `http://localhost:8080/callback` as its address and with a secret:

```sh
onlybash mcp add --transport http --client-id YOUR-ID --client-secret --callback-port 8080 my-server https://mcp.example.com/mcp
onlybash mcp add-json my-server '{"type":"http","url":"https://mcp.example.com/mcp","oauth":{"clientId":"YOUR-ID","callbackPort":8080}}' --client-secret
```

* `--client-secret` takes no value: it asks for the secret without showing it, or takes it from `MCP_CLIENT_SECRET`.
  `MCP_OAUTH_CALLBACK_PORT` stands in for `--callback-port` when there is a `--client-id`.
* The secret is kept with the tokens in `mcp-auth.json`, never in the settings. `mcp get` says only that there is one.
* It is sent to the server's token address only, over `https` or to this machine, and no redirect is followed. It belongs
  to the server's address, the client's id and the addresses in `"oauth"`: when one of them changes, or a project has a server of
  the same name elsewhere, it is not used.
* `onlybash mcp remove` and signing out delete it. To set another, remove the server and add it again.

**During a call.** When a server refuses a call because the sign-in has ended, the
conversation in your terminal asks you: it names the server and its address. Only after
your yes does your browser open, and once you are done there the call goes out once more.
A server can bring this question once an hour, whatever you answer; until then the call
fails and names the command. So it does with `-p`, in subagents and in the background.

**Headless.** On a machine without a browser (`onlybash mcp login --paste
NAME`), OnlyBash prints the authorization URL; open it on any device, sign in,
and paste back the address the browser was redirected to. The code and state
are checked, then the token is stored as above.

**Managing servers.**

```sh
onlybash mcp add files npx -y @modelcontextprotocol/server-filesystem .   # local scope
onlybash mcp add -s user -t http github https://api.githubcopilot.com/mcp/ -H "Authorization: Bearer \${GITHUB_TOKEN}"
onlybash mcp add -s project -e API_KEY='${API_KEY}' db uvx my-db-server   # writes .mcp.json
onlybash mcp add db -s user -- uvx my-db-server --read-only   # flags also after the name; after -- comes the command
onlybash mcp add-json docs '{"type":"http","url":"https://docs.example/mcp"}'
onlybash mcp add-json wiki - < server.json   # one from standard input
onlybash mcp list        # scope and live health of every server
onlybash mcp get github  # configuration, without secret values, and tool names
onlybash mcp approve db  # approve a project server here
onlybash mcp login github   # OAuth sign-in (--paste for a headless machine)
onlybash mcp logout github  # forget a stored OAuth token
onlybash mcp remove files
```

A name that the scope has already is not replaced: `mcp add` and `mcp add-json` say so and exit with 1; remove the old one first. A name that
is in several scopes is removed only with `-s`, and `mcp remove` lists them.

In the TUI, `/mcp` shows the same list, and a start-up line such as
`1 MCP server failed · /mcp` points at problems.

There is no restart step: each run reads the current config, and connections
are keyed by the server's config, so an added server or an edited entry is
used on the next run (a changed entry gets a fresh connection).

`mcp get`, `mcp list` and `/mcp` show `***` for the value of every header, of variables and arguments whose names
look like credentials, and of logins in an address. `${NAME}` stays as it is. A project's server that waits for your
approval is shown whole, so that you see what you approve; its page in `/mcp` has all of its entry.

### Importing servers from Claude Desktop

`onlybash mcp add-from-claude-desktop` lists the servers in Claude Desktop's settings and asks
which to add: `all`, `none`, or numbers. They go into the local scope; `-s user` makes them
available in every project. Keys written there are copied too.

It finds the settings on macOS, Windows and WSL. Elsewhere, name the file:
`onlybash mcp add-from-claude-desktop FILE`. A server whose name you have already gets a
number (`files_1`). One with a space or another character in its name is left out, and the
command says so.

### Importing from Claude Code, Codex, Gemini CLI and Cursor

`/import`, or `onlybash import` in a shell, brings over what you set up for another agent:

```
onlybash import                   # lists what all of them have, then asks
onlybash import claude            # settings, hooks, servers and notes of Claude Code
onlybash import codex --dry-run   # only lists
onlybash import cursor --yes      # for a script
```

In `/import` Space marks and Enter imports. With `-p` it only lists, and names the command
to run.

| | becomes |
| --- | --- |
| `AGENTS.override.md`, `GEMINI.md` | a copy at the end of `AGENTS.md`, which names where it is from |
| MCP servers | entries in your settings, or in the project's `.mcp.json` |
| prompts and commands | [commands](#skills); the places for arguments are rewritten |
| agents | [agents](agents.md), without their model |
| skills | skills, without hidden files and key files |
| Cursor's rules | rules; one with only a description, or none, a skill |

`~/.codex/AGENTS.md` and a project's `AGENTS.md` are read where they are. What of Claude Code
comes over is [below](#coming-from-claude-code). Your own things go to
`~/.onlybash`, those of the current folder to its `.onlybash`, `AGENTS.md` and `.mcp.json`.

* **No key is copied or shown.** Each value of a server's `env` and headers becomes a variable,
  `${NAME}`, also one that is no secret, and the list says which ones to set. So does what looks
  like a key in an argument or an address. An instruction, a command, an agent or a skill
  with what looks like a key is left out, with the file and the line.
* **An imported server does not start by itself.** Yours is off until `/mcp enable NAME`, a
  project's waits for `/mcp approve NAME`.
* **Nothing is replaced unasked.** Where you have something else by that name, it is not marked,
  `all` and `--yes` leave it, and picking it asks once more.
* What has no counterpart, such as a list of a server's tools, is named and left out. Look at
  that before you turn a server on.

#### Coming from Claude Code

Much needs no import: OnlyBash reads `CLAUDE.md`, rules, skills, commands, agents, output styles,
themes, workflows and the agents' memory in `~/.claude` and in a project's `.claude`, and a
project's `.mcp.json`, where they are, also when they change later. `onlybash import claude` brings
over the rest. It changes nothing in `~/.claude` or `~/.claude.json`.

| of Claude Code | here |
| --- | --- |
| `settings.json`, yours, the project's and `settings.local.json` | the settings that OnlyBash knows, in the file of the same name; those without effect are named |
| permission rules and folders | added to yours; none of yours goes. A rule that may mean something else here is named |
| a project's allow rules and other settings that [no repository can set](configuration.md#what-a-committed-file-may-set) | not marked: if you pick them they go to `.onlybash/settings.local.json`, your own file for this project |
| `env` | under OnlyBash's names where these differ. What may be a key is named and not copied |
| hooks | added to yours. **None runs until you approve them in `/hooks`.** The scripts stay where they are |
| `statusLine`, `fileSuggestion`, `apiKeyHelper` | the same command, shown before you agree |
| `model`, the mode `bypassPermissions` | not marked: pick them if you want them |
| MCP servers in `~/.claude.json`, yours and those for this project only | off until `/mcp enable NAME`; a project's go to `.onlybash/settings.local.json` |
| `keybindings.json` | a copy |
| auto memory of this project | a copy, when OnlyBash has no notes about it yet |
| plugins that were on | the commands that install them, to look at each |
| approvals of a project's servers, trust in folders, the login, conversations | stay there. OnlyBash asks anew |

A `settings.local.json` that came with the repository is left out. `CLAUDE_CONFIG_DIR` is where it
looks when it is set.

It copies once. A later change over there comes with the next import. The agent cannot run
it for you, except with `--dry-run`.

### OnlyBash as an MCP server

`onlybash mcp serve` is an MCP server on standard input and output. It gives another program,
such as Claude Desktop, one tool: `bash`, which runs commands in the folder where it was
started.

```json
{"mcpServers": {"onlybash": {"command": "/home/me/.local/bin/onlybash", "args": ["mcp", "serve"]}}}
```

A client that cannot set the folder needs a small script that changes to it first.

* **The other program asks you, not OnlyBash.** What your settings do not refuse runs.
* Your `deny` rules for the folder hold. What an `ask` rule names is refused, as nobody can be
  asked, and so is a [dangerous removal](configuration.md#dangerous-removals). A change of the rules counts at once.
* With `disableBypassPermissionsMode` only commands that read run, and those you allowed.
* The [sandbox](configuration.md#command-sandbox) of your settings holds. It is off unless you turned it on.
* Your [hooks](configuration.md#hooks) for `Bash` run before and after each command, once you
  approved them, and can refuse or change it. When a hook asks, the command is refused. So it is
  when a hook for it cannot run: it is not approved, its script changed or is gone, it takes too
  long, or it is a `prompt`, `agent` or `mcp_tool` hook, as there is no model and no server here. The
  answer says which hook. Hooks for other events, such as `SessionStart`, do not run.
* Nothing stays in the background.

## How a run gets them

The TUI sends its working directory as the task's `metadata.project_dir`.
The per-user daemon discovers that project's skills and MCP servers for each
run, and delegated subagents inherit the directory. A server started with
`onlybash server` is shared, so it ignores `project_dir` and uses only the
user-level skills and servers of the account it runs as. MCP connections stay
open between runs and are restarted if their configuration changes; a server
that failed is retried by the next run after 30 seconds.

`GET /v1/skills` and `GET /v1/mcp` report what a run would get (see
`docs/api.md`).
